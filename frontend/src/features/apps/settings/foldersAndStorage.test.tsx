/**
 * @file foldersAndStorage.test.tsx
 * @description The Settings tab's Storage card (rows for App data and Files with the disk, its type, the size and equal Move buttons) and the Folders editor with its picker: it opens as a labelled listbox grouped by disk, takes a typed path or a store name, picks with the keyboard, makes a new folder with the existing folder creation, lists the backup disk off, and sends the whole folder list on a change.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FolderSetting } from '@/api';
import { useAppPanelStore } from '@/stores/appPanelStore';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { backupDisk, dataDisk, disksList, labelledApp, mapOf, spareDisk, systemDisk } from '../storage/storageFixtures';
import { FoldersEditor } from './FoldersEditor';
import { StorageCard } from './StorageCard';

const api = vi.hoisted(() => ({ planMove: vi.fn(), listDisks: vi.fn(), getStorageMap: vi.fn(), getUsage: vi.fn(), getDockerPage: vi.fn(), getBackups: vi.fn(), createFolder: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const rows: FolderSetting[] = [
  { source: '/srv/yard/apps/harbour/data', target: '/config', readOnly: false, kind: 'bind' },
  { source: 'harbour_db', target: '/db', readOnly: true, kind: 'volume' },
];

beforeEach(() => {
  vi.clearAllMocks();
  api.getUsage.mockResolvedValue({ disks: [], folders: [], apps: [], appsKnown: true, measuring: false });
  api.getDockerPage.mockResolvedValue({ volumes: [] });
  api.getBackups.mockResolvedValue({ jobs: [] });
  api.listDisks.mockResolvedValue(disksList);
  api.getStorageMap.mockResolvedValue(mapOf(systemDisk, dataDisk, spareDisk, backupDisk));
  useDisksStore.setState({ list: null });
  useStorageMapStore.setState({ map: null, error: null });
  useAppPanelStore.setState({ volumes: {}, jobs: null });
});

describe('the Storage card', () => {
  it('has a row for App data and Files with disk, type, folder inside the app, size and Move buttons', async () => {
    render(<StorageCard app={labelledApp} />);
    const data = await screen.findByTestId('storage-data');
    expect(data).toHaveTextContent('Settings and database');
    expect(data).toHaveTextContent('/config');
    expect(data).toHaveTextContent('system');
    await waitFor(() => expect(data).toHaveTextContent('NVMe'));
    const files = screen.getByTestId('storage-files');
    expect(files).toHaveTextContent('What you put in');
    expect(files).toHaveTextContent('/books');
    expect(files).toHaveTextContent('data1');
    expect(files).toHaveTextContent('38GB');
    expect(within(data).getByRole('button', { name: 'Move app data…' })).toHaveClass('w-[150px]');
    expect(within(files).getByRole('button', { name: 'Move files…' })).toHaveClass('w-[150px]');
    expect(screen.getByText(/A move copies everything to the other disk/)).toBeInTheDocument();
  });

  it('opens the move dialog for the files', async () => {
    api.planMove.mockResolvedValue({ id: 'm', kind: 'app-files', plan: null, state: 'planned' });
    render(<StorageCard app={labelledApp} />);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move files…' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Move files…' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'harbour' })));
  });
});

describe('the Folders editor and its picker', () => {
  const app = { slug: 'harbour', name: 'Harbour' };

  function setup(initial: FolderSetting[] = rows) {
    const save = vi.fn().mockResolvedValue(null);
    render(<FoldersEditor service="web" rows={initial} app={app} save={save} />);
    return save;
  }

  it('shows each row as the path inside the app, a picker button naming the folder and its disk, Read-only and remove', async () => {
    setup();
    expect(screen.getByLabelText('web path inside 1')).toHaveValue('/config');
    const picker = await screen.findByRole('button', { name: "web folder 1: Harbour's app data" });
    expect(picker).toHaveTextContent('/srv/yard/apps/harbour/data');
    expect(picker).toHaveAttribute('aria-haspopup', 'listbox');
    expect(screen.getByRole('button', { name: 'web folder 2: harbour_db' })).toHaveTextContent('Kept by Docker');
    expect(screen.getByRole('switch', { name: 'web read-only 2' })).toBeChecked();
    expect(screen.getByRole('button', { name: 'Stop using /config in web' })).toBeInTheDocument();
    expect(screen.queryByText(/volume/i)).toBeNull();
  });

  it('opens a listbox grouped by disk with notes and sizes, and lists the backup disk off', async () => {
    setup();
    fireEvent.click(await screen.findByRole('button', { name: /web folder 1/ }));
    const list = screen.getByRole('listbox');
    const d1 = within(list).getByRole('group', { name: 'data1' });
    expect(within(d1).getByRole('option', { name: /Harbour's files/ })).toHaveTextContent("this app's files");
    expect(within(d1).getByRole('option', { name: /Photos/ })).toHaveTextContent('shared');
    expect(within(d1).getByRole('option', { name: /Photos/ })).toHaveTextContent('2.1 TB');
    expect(within(list).getByRole('option', { name: 'New folder on data2…' })).toBeInTheDocument();
    expect(within(list).getByRole('group', { name: 'backup-usb' })).toHaveAttribute('aria-disabled', 'true');
    expect(within(list).getByText("Only for Yard's backups")).toBeInTheDocument();
    expect(within(list).getByRole('option', { name: /Harbour's app data/ })).toHaveAttribute('aria-selected', 'true');
  });

  it('picks with the keyboard and sends the whole list', async () => {
    const save = setup();
    fireEvent.click(await screen.findByRole('button', { name: /web folder 1/ }));
    const search = screen.getByRole('combobox');
    fireEvent.change(search, { target: { value: 'archive' } });
    fireEvent.keyDown(search, { key: 'Enter' });
    await waitFor(() => expect(save).toHaveBeenCalled());
    expect(save).toHaveBeenLastCalledWith([expect.objectContaining({ source: '/mnt/data2/Archive', target: '/config', kind: 'bind' }), expect.objectContaining({ source: 'harbour_db', kind: 'volume' })]);
    expect(screen.queryByRole('listbox')).toBeNull();
  });

  it('still takes a typed path or a store name', async () => {
    const save = setup();
    fireEvent.click(await screen.findByRole('button', { name: /web folder 1/ }));
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '/mnt/elsewhere/pics' } });
    fireEvent.click(screen.getByRole('option', { name: /Use “\/mnt\/elsewhere\/pics”/ }));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith([expect.objectContaining({ source: '/mnt/elsewhere/pics', kind: 'bind' }), expect.anything()]));
    fireEvent.click(screen.getByRole('button', { name: /web folder 2/ }));
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'cache_vol' } });
    expect(screen.getByRole('option', { name: /Use “cache_vol”/ })).toHaveTextContent('A Docker store');
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Enter' });
    await waitFor(() => expect(save).toHaveBeenLastCalledWith([expect.anything(), expect.objectContaining({ source: 'cache_vol', kind: 'volume' })]));
  });

  it('closes on Escape and gives the focus back to the button', async () => {
    setup();
    const button = await screen.findByRole('button', { name: /web folder 1/ });
    fireEvent.click(button);
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(button).toHaveFocus();
  });

  it('makes a new folder on a disk with the folder creation and uses it', async () => {
    api.createFolder.mockResolvedValue({ id: 'f1', name: 'Music', disk: 'c', abs: '/mnt/data2/music' });
    const save = setup();
    fireEvent.click(await screen.findByRole('button', { name: /web folder 1/ }));
    fireEvent.click(screen.getByRole('option', { name: 'New folder on data2…' }));
    fireEvent.change(screen.getByLabelText('New folder on data2'), { target: { value: 'Music' } });
    fireEvent.click(screen.getByRole('button', { name: 'Make the folder' }));
    await waitFor(() => expect(api.createFolder).toHaveBeenCalledWith({ name: 'Music', disk: 'c', path: 'music' }));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith([expect.objectContaining({ source: '/mnt/data2/music' }), expect.anything()]));
  });

  it('adds an empty row that waits for a folder, and removes a row', async () => {
    const save = setup();
    fireEvent.click(screen.getByRole('button', { name: 'Add a folder' }));
    expect(await screen.findByRole('button', { name: 'web folder 3' })).toHaveTextContent('Choose a folder');
    fireEvent.click(screen.getByRole('button', { name: 'Stop using /config in web' }));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith([expect.objectContaining({ target: '/db' })]));
  });
});
