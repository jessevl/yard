/**
 * @file LinkedFoldersSection.test.tsx
 * @description "Folders Drift can see": hidden for other apps, rows with the disk and "Read-only in Drift", the add menu listing only folders not yet linked, adding and removing send the whole list and follow the job, a failed job shows its error, and an old Drift is told to update first.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, Folder, LinkedFolders } from '@/api';
import { useFoldersStore } from '@/stores/foldersStore';
import { useLinkedStore } from '@/stores/linkedStore';
import { LinkedFoldersSection } from './LinkedFoldersSection';

const api = vi.hoisted(() => ({ getSuiteLinked: vi.fn(), setSuiteLinked: vi.fn(), getJob: vi.fn(), listFolders: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const app = (slug: string) => ({ slug, name: slug === 'drift' ? 'Drift' : 'Harbour', containers: [] }) as unknown as App;
const folder = (id: string, name: string, diskName: string, available = true) => ({ id, name, diskName, disk: 'd', path: name, abs: `/mnt/${name}`, available, bytes: null, measuredAt: null, apps: [] }) as Folder;
const folders = [folder('fm', 'Media', 'data1'), folder('fs', 'Family share', 'data2'), folder('fx', 'Archive', 'usb1', false)];
const linked = (ids: string[], outdated = false): LinkedFolders => ({
  folders: ids,
  linked: ids.map((id) => {
    const f = folders.find((x) => x.id === id) as Folder;
    return { id, name: f.name, diskName: f.diskName, path: f.path, available: f.available, link: f.name };
  }),
  since: '0.2.0',
  outdated,
});
const job = (status: string, error = '') => ({ id: 'j1', status, error, message: '' });

beforeEach(() => {
  vi.clearAllMocks();
  useLinkedStore.setState({ apps: {}, busy: null, job: undefined, errors: {} });
  useFoldersStore.setState({ folders: null });
  api.listFolders.mockResolvedValue(folders);
});

describe('LinkedFoldersSection', () => {
  it('is not shown for another app', async () => {
    render(<LinkedFoldersSection app={app('harbour')} />);
    await new Promise((r) => setTimeout(r, 10));
    expect(api.getSuiteLinked).not.toHaveBeenCalled();
    expect(screen.queryByText('Folders Drift can see')).toBeNull();
  });

  it('lists the linked folders with their disk and the read-only line', async () => {
    api.getSuiteLinked.mockResolvedValue(linked(['fm']));
    render(<LinkedFoldersSection app={app('drift')} />);
    const row = await screen.findByTestId('linked-fm');
    expect(row).toHaveTextContent('Media');
    expect(row).toHaveTextContent('data1 · Read-only in Drift');
    expect(screen.getByText(/Copy into Drive/)).toHaveTextContent('Drift shows these folders read-only');
  });

  it('offers only the folders not linked yet and links the one picked', async () => {
    api.getSuiteLinked.mockResolvedValueOnce(linked(['fm'])).mockResolvedValue(linked(['fm', 'fs']));
    api.setSuiteLinked.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('succeeded'));
    render(<LinkedFoldersSection app={app('drift')} />);
    await screen.findByTestId('linked-fm');
    await waitFor(() => expect(useFoldersStore.getState().folders).not.toBeNull());
    fireEvent.click(screen.getByRole('button', { name: 'Add a folder' }));
    const menu = screen.getByRole('menu', { name: 'Folders to add' });
    const items = within(menu).getAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual(['Family sharedata2', 'Archiveusb1 · disk not ready']);
    expect(items[1]).toBeDisabled();
    fireEvent.click(items[0] as HTMLElement);
    await waitFor(() => expect(api.setSuiteLinked).toHaveBeenCalledWith('drift', ['fm', 'fs']));
    expect(await screen.findByTestId('linked-fs')).toBeInTheDocument();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('removes a folder by sending the rest of the list, and shows the restart while the job runs', async () => {
    api.getSuiteLinked.mockResolvedValueOnce(linked(['fm', 'fs'])).mockResolvedValue(linked(['fs']));
    api.setSuiteLinked.mockResolvedValue('j1');
    let finish: (j: unknown) => void = () => undefined;
    api.getJob.mockReturnValueOnce(new Promise((r) => (finish = r)));
    render(<LinkedFoldersSection app={app('drift')} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Stop showing Media in Drift' }));
    await waitFor(() => expect(api.setSuiteLinked).toHaveBeenCalledWith('drift', ['fs']));
    expect(await screen.findByRole('status')).toHaveTextContent('Restarting Drift');
    expect(screen.getByRole('button', { name: 'Add a folder' })).toBeDisabled();
    finish(job('succeeded'));
    await waitFor(() => expect(screen.queryByTestId('linked-fm')).toBeNull());
    expect(screen.queryByText(/Restarting Drift/)).toBeNull();
  });

  it('shows why a failed job failed', async () => {
    api.getSuiteLinked.mockResolvedValue(linked([]));
    api.setSuiteLinked.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('failed', 'compose up failed: boom'));
    render(<LinkedFoldersSection app={app('drift')} />);
    await screen.findByText('No folders linked yet.');
    await waitFor(() => expect(useFoldersStore.getState().folders).not.toBeNull());
    fireEvent.click(screen.getByRole('button', { name: 'Add a folder' }));
    fireEvent.click(screen.getByRole('menuitem', { name: /Media/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent('compose up failed: boom');
  });

  it('tells an old Drift to update first and does not offer to add', async () => {
    api.getSuiteLinked.mockResolvedValue(linked([], true));
    render(<LinkedFoldersSection app={app('drift')} />);
    expect(await screen.findByText(/Update Drift first/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Add a folder' })).toBeDisabled();
  });
});
