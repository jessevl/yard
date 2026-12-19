/**
 * @file folders.test.tsx
 * @description The Folders screen as a panel: a folder row opens its panel with what uses it, "Share this folder" links to a new share for it, removing names what still points at the folder and shows the server's 409.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, Folder, Share } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { useFoldersStore } from '@/stores/foldersStore';
import { FolderPanel } from './FolderPanel';
import { RemoveFolderDialog } from './FolderDialogs';
import { FoldersPage } from './FoldersPage';

const api = vi.hoisted(() => ({
  listFolders: vi.fn(),
  deleteFolder: vi.fn(),
  getFolderHistory: vi.fn(),
  getUsage: vi.fn(),
  listDisks: vi.fn(),
  listShares: vi.fn(),
  getBackups: vi.fn(),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const MEDIA: Folder = { id: 'f1', name: 'Media', disk: 'd1', diskName: 'data1', path: 'Media', abs: '/mnt/data1/Media', available: true, bytes: 1.4e12, measuredAt: null, apps: ['Jellyfin'] };
const SHARE = { id: 's1', name: 'Movies', folder: 'f1' } as Share;
const JOB = { id: 'j1', name: 'Family', sources: { apps: [], folders: ['/mnt/data1/Media'], settings: false } } as unknown as BackupJob;

beforeEach(() => {
  vi.clearAllMocks();
  api.listFolders.mockResolvedValue([MEDIA]);
  api.deleteFolder.mockResolvedValue(undefined);
  api.getUsage.mockResolvedValue(null);
  api.getFolderHistory.mockResolvedValue({ range: '30d', points: [] });
  api.listShares.mockResolvedValue({ shares: [SHARE], status: {} });
  api.getBackups.mockResolvedValue({ jobs: [JOB] });
  api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: false, checkedAt: '' });
  useDisksStore.setState({ list: null });
  useFoldersStore.setState({ folders: [MEDIA], usage: null, history: {}, error: null });
});

describe('FolderPanel', () => {
  it('shows the apps, shares and backup jobs that use the folder and links to a new share', async () => {
    render(<FolderPanel folder={MEDIA} onRename={() => undefined} onRemove={() => undefined} />);
    expect(screen.getByText('Jellyfin')).toBeInTheDocument();
    expect(await screen.findByText('Movies')).toBeInTheDocument();
    expect(screen.getByText('Family')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Share this folder' })).toHaveAttribute('href', '/storage/shares?open=new&folder=f1');
  });
});

describe('FoldersPage', () => {
  it('opens a folder from its row without a router', async () => {
    render(<FoldersPage />);
    const row = await screen.findByTestId('folder-Media');
    fireEvent.click(within(row).getByRole('button', { name: 'Media' }));
    expect(row).toHaveAttribute('aria-current', 'true');
    expect(within(row).getByRole('button', { name: 'Media actions' })).toBeInTheDocument();
  });
});

describe('RemoveFolderDialog', () => {
  it('names what still points at the folder and shows the server refusal', async () => {
    api.deleteFolder.mockRejectedValue(new ClientResponseError({ status: 409, response: { message: 'The share Movies still uses this folder.' } }));
    render(<RemoveFolderDialog folder={MEDIA} uses={{ shares: [SHARE], jobs: [JOB] }} onClose={() => undefined} />);
    expect(screen.getByRole('dialog')).toHaveTextContent('Still pointing at it: apps Jellyfin; shares Movies; backup jobs Family');
    fireEvent.click(screen.getByRole('button', { name: 'Remove folder' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The share Movies still uses this folder.');
  });

  it('removes a folder nothing uses and reports it', async () => {
    api.deleteFolder.mockResolvedValue(undefined);
    const onRemoved = vi.fn();
    render(<RemoveFolderDialog folder={{ ...MEDIA, apps: [] }} uses={{ shares: [], jobs: [] }} onClose={() => undefined} onRemoved={onRemoved} />);
    fireEvent.click(screen.getByRole('button', { name: 'Remove folder' }));
    await waitFor(() => expect(onRemoved).toHaveBeenCalled());
    expect(api.deleteFolder).toHaveBeenCalledWith('f1');
  });
});
