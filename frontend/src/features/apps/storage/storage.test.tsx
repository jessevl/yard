/**
 * @file storage.test.tsx
 * @description An app's Storage on its screens: the panel section (rows for App data and Files with disk, backup word and size, the two Move buttons or the reason they are off, the files hint, Files for an app whose files are still inside `./data` with its own Move files…, the folders disclosure), the Overview tiles (size, disk, backup word, Move…, a running move, the old copy) and the words (no "state", "mounts", "volumes", "bind"). A move is planned with the requests of the moves API.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { move, plan } from '@/lib/moveFixtures';
import { useAppPanelStore } from '@/stores/appPanelStore';
import { useDisksStore } from '@/stores/disksStore';
import { useMovesStore } from '@/stores/movesStore';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { StorageSection } from './StorageSection';
import { OldCopies, StorageTiles } from './StorageTiles';
import { useAppStorage } from './useAppStorage';
import { backupDisk, dataDisk, disksList, labelledApp, mapOf, plainApp, spareDisk, systemDisk } from './storageFixtures';
import type { App } from '@/api';

const sameDisk = { ...systemDisk, use: ['apps', 'files'], parts: [systemDisk.parts[0], { ...systemDisk.parts[0], role: 'files', path: '/srv/yard/apps/harbour/data/books', bytes: 5e9 }] };
const unsplitEntry = { id: 'harbour', name: 'Harbour', placement: { state: { serial: 'SYS', name: 'system' }, files: null, filesInState: true } };
// The same app with the yard.files label on a folder inside its data (no bind of its own), and no catalogue entry.
const labelledInside = { slug: 'harbour', name: 'Harbour', containers: [{ files: ['/config/books'], mounts: [{ type: 'bind', source: '/srv/yard/apps/harbour/data', destination: '/config', rw: true }] }] } as unknown as App;

const api = vi.hoisted(() => ({ planMove: vi.fn(), listDisks: vi.fn(), getStorageMap: vi.fn(), getUsage: vi.fn(), getDockerPage: vi.fn(), getBackups: vi.fn(), listMoves: vi.fn(), listPrebuilt: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: React.ReactNode }) => <a href={href} {...rest}>{children}</a> }));

function Tiles({ app }: { app: App }) {
  const storage = useAppStorage(app);
  return (
    <>
      <StorageTiles storage={storage} />
      <OldCopies app={app} />
      {storage.dialog}
    </>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getUsage.mockResolvedValue({ disks: [], folders: [], apps: [], appsKnown: true, measuring: false });
  api.getDockerPage.mockResolvedValue({ volumes: [{ name: 'harbour_db', size: 90e6 }] });
  api.getBackups.mockResolvedValue({ jobs: [] });
  api.listMoves.mockResolvedValue([]);
  api.listDisks.mockResolvedValue(disksList);
  api.listPrebuilt.mockResolvedValue([]);
  api.getStorageMap.mockResolvedValue(mapOf(systemDisk, dataDisk, spareDisk, backupDisk));
  useCatalogueStore.getState().reset();
  useDisksStore.setState({ list: null });
  useStorageMapStore.setState({ map: null, error: null });
  useAppPanelStore.setState({ volumes: {}, jobs: null });
  useMovesStore.setState({ moves: null, error: null, actionError: null });
});

describe('the side panel Storage section', () => {
  it('has a row for App data and one for Files with the disk, the backup word and the size', async () => {
    render(<StorageSection app={labelledApp} />);
    const data = await screen.findByTestId('place-data');
    expect(data).toHaveTextContent('App data');
    expect(data).toHaveTextContent('on system');
    // The named store counts as app data (210 MB and 90 MB) and no backup job covers it, so the whole is not backed up.
    expect(data).toHaveTextContent('Not backed up');
    await waitFor(() => expect(data).toHaveTextContent('300MB'));
    const files = screen.getByTestId('place-files');
    expect(files).toHaveTextContent('on data1');
    expect(files).toHaveTextContent('Not backed up');
    expect(files).toHaveTextContent('38GB');
    expect(screen.getByRole('button', { name: 'Move app data…' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move files…' })).toBeInTheDocument();
  });

  it('truncates nothing and never says state, mounts, volumes or bind', async () => {
    const { container } = render(<StorageSection app={labelledApp} />);
    await screen.findByTestId('place-files');
    fireEvent.click(screen.getByRole('button', { name: /Folders inside the app/ }));
    expect(container.querySelector('.truncate')).toBeNull();
    expect(container.textContent).not.toMatch(/\b(state|mounts?|volumes?|bind)\b/i);
  });

  it('shows the folders inside the app only when asked, each with what it holds', async () => {
    render(<StorageSection app={labelledApp} />);
    await screen.findByTestId('place-data');
    expect(screen.queryByTestId('mount-/config')).toBeNull();
    const toggle = screen.getByRole('button', { name: /Folders inside the app/ });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByTestId('mount-/config')).toHaveTextContent('App data');
    expect(screen.getByTestId('mount-/books')).toHaveTextContent('Files');
    expect(screen.getByTestId('mount-/var/lib/db')).toHaveTextContent('App data');
  });

  it('plans the move of the app’s files to the first other Files disk, with no sources', async () => {
    api.planMove.mockResolvedValue(move({ plan: null }));
    render(<StorageSection app={labelledApp} />);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move files…' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Move files…' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'harbour', destDisk: 'D2' })));
    expect(api.planMove.mock.calls[0]?.[0]).not.toHaveProperty('sources');
  });

  it('plans an app-state move for Move app data… where another Apps disk is ready', async () => {
    const fast = { ...systemDisk, serial: 'FAST', name: 'fast', role: 'data', parts: [] };
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, fast));
    api.planMove.mockResolvedValue(move({ plan: null }));
    render(<StorageSection app={plainApp} />);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move app data…' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Move app data…' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-state', app: 'harbour', destDisk: 'FAST' })));
  });

  it('turns a button off and says why when there is nowhere to go', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, backupDisk));
    render(<StorageSection app={plainApp} />);
    const button = await screen.findByRole('button', { name: 'Move app data…' });
    expect(button).toBeDisabled();
    expect(button).toHaveAttribute('title', 'No other disk is set up for apps.');
    expect(screen.getByText('App data: No other disk is set up for apps.')).toBeInTheDocument();
  });

  it('keeps the hint that files are on an Apps disk while a Files disk exists', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, { ...dataDisk, parts: [] }));
    render(<StorageSection app={labelledApp} />);
    expect(await screen.findByTestId('files-hint')).toHaveTextContent('Its files are on system. data1 is for files.');
  });

  it('shows Files with Move files… for an app whose files are still inside `./data`, with no separate offer', async () => {
    // The map has not listed the files yet: the catalogue says they are inside the app data, so Files shows as measuring.
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, { ...dataDisk, parts: [] }));
    api.listPrebuilt.mockResolvedValue([unsplitEntry]);
    render(<StorageSection app={plainApp} />);
    const files = await screen.findByTestId('place-files');
    await waitFor(() => expect(files).toHaveTextContent('on system'));
    expect(files).toHaveTextContent('Not measured yet');
    expect(screen.queryByTestId('files-split-harbour')).toBeNull();
    api.planMove.mockResolvedValue(move({ plan: null }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move files…' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Move files…' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'harbour', destDisk: 'D1' })));
  });

  it('shows the size of the files of an unsplit app from the map, on the same disk as its app data', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(sameDisk, { ...dataDisk, parts: [] }));
    api.listPrebuilt.mockResolvedValue([unsplitEntry]);
    render(<StorageSection app={plainApp} />);
    const files = await screen.findByTestId('place-files');
    expect(files).toHaveTextContent('on system');
    await waitFor(() => expect(files).toHaveTextContent('5GB'));
    expect(screen.getByTestId('place-data')).toHaveTextContent('210MB');
  });
});

describe('the Overview tiles', () => {
  it('shows App data and Files tiles with size, disk, free space, backup word and Move…', async () => {
    render(<Tiles app={labelledApp} />);
    const data = await screen.findByTestId('tile-data');
    expect(data).toHaveTextContent('Settings and database');
    expect(data).toHaveTextContent('On system');
    expect(data).toHaveTextContent('NVMe');
    expect(data).toHaveTextContent('300 GB free');
    expect(data).toHaveTextContent('Not backed up');
    const files = screen.getByTestId('tile-files');
    expect(files).toHaveTextContent('What you put in');
    expect(files).toHaveTextContent('38GB');
    expect(files).toHaveTextContent('On data1');
    expect(files).toHaveTextContent('2.7 TB free');
    expect(files).toHaveTextContent('Not backed up');
    expect(within(files).getByRole('link', { name: 'Back up' })).toHaveAttribute('href', '/backups');
    expect(within(files).getByRole('button', { name: 'Move…' })).toBeInTheDocument();
    expect(within(data).getByRole('button', { name: 'Move…' })).toBeInTheDocument();
  });

  it('shows only App data for an app with no files part, and still two tiles when both are on one disk', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk));
    const { unmount } = render(<Tiles app={plainApp} />);
    expect(await screen.findByTestId('tile-data')).toHaveTextContent('Backed up');
    expect(screen.queryByTestId('tile-files')).toBeNull();
    unmount();
    const one = { ...systemDisk, use: ['apps', 'files'], parts: [systemDisk.parts[0], { ...systemDisk.parts[0], role: 'files', path: '/srv/yard/apps/harbour/books', bytes: 5e9 }] };
    api.getStorageMap.mockResolvedValue(mapOf(one));
    useStorageMapStore.setState({ map: null, error: null });
    render(<Tiles app={plainApp} />);
    expect(await screen.findByTestId('tile-files')).toHaveTextContent('On system');
    expect(screen.getByTestId('tile-data')).toHaveTextContent('On system');
  });

  it('shows both tiles for an unsplit catalogue app, with and without the label, each with its size', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(sameDisk, { ...dataDisk, parts: [] }));
    api.listPrebuilt.mockResolvedValue([unsplitEntry]);
    const { unmount } = render(<Tiles app={plainApp} />);
    const files = await screen.findByTestId('tile-files');
    await waitFor(() => expect(files).toHaveTextContent('5GB'));
    expect(files).toHaveTextContent('On system');
    expect(screen.getByTestId('tile-data')).toHaveTextContent('210MB');
    expect(screen.getByTestId('tile-data')).toHaveTextContent('On system');
    unmount();
    // With the label on a folder inside the data and no catalogue entry at all.
    api.listPrebuilt.mockResolvedValue([]);
    useCatalogueStore.getState().reset();
    useStorageMapStore.setState({ map: null, error: null });
    render(<Tiles app={labelledInside} />);
    const again = await screen.findByTestId('tile-files');
    await waitFor(() => expect(again).toHaveTextContent('5GB'));
    expect(screen.getByTestId('tile-data')).toHaveTextContent('210MB');
  });

  it('falls back to a Files part with no size yet while the map has not caught up, and Move… splits them out of the app data', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, { ...dataDisk, parts: [] }));
    api.listPrebuilt.mockResolvedValue([unsplitEntry]);
    api.planMove.mockResolvedValue(move({ plan: null }));
    render(<Tiles app={plainApp} />);
    const files = await screen.findByTestId('tile-files');
    expect(files).toHaveTextContent('Not measured yet');
    const button = within(files).getByRole('button', { name: 'Move…' });
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'harbour', destDisk: 'D1' })));
  });

  it('turns the Files Move… off with the reason when no other disk is set up for files', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(sameDisk, backupDisk));
    api.listPrebuilt.mockResolvedValue([unsplitEntry]);
    render(<Tiles app={plainApp} />);
    const button = within(await screen.findByTestId('tile-files')).getByRole('button', { name: 'Move…' });
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription('No other disk is set up for files.');
  });

  it('turns Move… off with the reason when there is no disk to go to', async () => {
    api.getStorageMap.mockResolvedValue(mapOf(systemDisk, backupDisk));
    render(<Tiles app={plainApp} />);
    const button = within(await screen.findByTestId('tile-data')).getByRole('button', { name: 'Move…' });
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription('No other disk is set up for apps.');
  });

  it('shows a running move on its tile with progress and a link to Moves', async () => {
    const running = move({ state: 'running', phase: 'copy', progress: { bytes: 16e9, rate: 1, percent: 42, files: 100, etaSeconds: 240, updatedAt: '' }, plan: { ...plan(), bytes: 38e9 }, app: 'harbour' });
    api.listMoves.mockResolvedValue([running]);
    render(<Tiles app={labelledApp} />);
    const tile = await screen.findByTestId('moving-files');
    expect(tile).toHaveTextContent('42%');
    expect(tile).toHaveTextContent('16 GB of 38 GB');
    expect(tile).toHaveTextContent('about 4 minutes left');
    expect(within(tile).getByRole('progressbar', { name: 'Moving files' })).toHaveAttribute('aria-valuenow', '42');
    expect(within(tile).getByRole('link', { name: 'Moves' })).toHaveAttribute('href', '/storage/moves');
    expect(within(screen.getByTestId('tile-files')).getByRole('button', { name: 'Move…' })).toBeDisabled();
    expect(screen.queryByTestId('moving-data')).toBeNull();
  });

  it('offers the old copy after a finished move: remove it or move back', async () => {
    const done = move({ state: 'done', phase: 'done', app: 'harbour', finished: '2026-11-09T12:00:00Z', report: { verified: true, copiedFiles: 4812, sourceRemoved: false } as never });
    api.listMoves.mockResolvedValue([done]);
    api.planMove.mockResolvedValue(move({ plan: null }));
    render(<Tiles app={labelledApp} />);
    const card = await screen.findByTestId(`old-copy-${done.id}`);
    expect(card).toHaveTextContent('Old copy on system');
    expect(card).toHaveTextContent('Harbour uses data1 now');
    expect(within(card).getByRole('button', { name: 'Remove old copy…' })).toBeInTheDocument();
    fireEvent.click(within(card).getByRole('button', { name: 'Move back' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'harbour', destDisk: 'SYS' })));
  });
});
