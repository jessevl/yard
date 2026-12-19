/**
 * @file moveRepoint.test.tsx
 * @description The plan sheet of a folder move that points apps at the new place, and of an app move that is refused because other things use the files: the apps are named, and "Move <folder> instead" plans the folder's move.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MoveRequest } from '@/api';
import { move, plan } from '@/lib/moveFixtures';
import { useDisksStore } from '@/stores/disksStore';
import { useMovesStore } from '@/stores/movesStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { MovePlanDialog } from './MovePlanDialog';

const api = vi.hoisted(() => ({ planMove: vi.fn(), startMove: vi.fn(), getStorageMap: vi.fn(), listDisks: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

beforeEach(() => {
  vi.clearAllMocks();
  useMovesStore.setState({ moves: null, error: null, actionError: null });
  useStorageMapStore.setState({ map: null, error: null });
  useDisksStore.setState({ list: null });
  api.getStorageMap.mockRejectedValue(new Error('no map'));
  api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: false, checkedAt: '' });
});

const folderRequest: MoveRequest = { kind: 'folder', folder: 'f1', destDisk: 'D1' };

describe('a folder move that repoints apps', () => {
  it('names the apps Yard stops and points at the new place', async () => {
    const repoints = [
      { app: 'radarr', name: 'Radarr', mounts: [{ service: 'web', target: '/data', from: '/mnt/data1/media', to: '/mnt/data2/media' }] },
      { app: 'sonarr', name: 'Sonarr', mounts: [{ service: 'web', target: '/data', from: '/mnt/data1/media', to: '/mnt/data2/media' }] },
    ];
    api.planMove.mockResolvedValue(move({ kind: 'folder', app: '', plan: plan({ appStops: ['Radarr', 'Sonarr'], repoints }) }));
    render(<MovePlanDialog request={folderRequest} onClose={vi.fn()} />);
    const box = await screen.findByTestId('move-repoints');
    expect(within(box).getByText('Yard stops these apps, points them at the new place and checks they start:')).toBeInTheDocument();
    expect(within(box).getByText('Radarr')).toBeInTheDocument();
    expect(within(box).getByText('Sonarr')).toBeInTheDocument();
    expect(screen.queryByText('Radarr stops')).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move' })).toBeEnabled());
  });

  it('shows no apps section when no app uses the folder', async () => {
    api.planMove.mockResolvedValue(move({ kind: 'folder', app: '', plan: plan({ appStops: [], repoints: [] }) }));
    render(<MovePlanDialog request={folderRequest} onClose={vi.fn()} />);
    await screen.findByText('While it moves');
    expect(screen.queryByTestId('move-repoints')).not.toBeInTheDocument();
  });
});

describe('an app move over files that others use', () => {
  const problem = 'Radarr, Jellyfin and 4 more use these files too. Move the folder "Media stack" instead: Yard points every app that uses it at the new place.';

  it('says why Move is off and offers the folder\'s move, which plans again', async () => {
    api.planMove
      .mockResolvedValueOnce(move({ plan: plan({ ok: false, problems: [problem], useFolder: { id: 'f9', name: 'Media stack' } }) }))
      .mockResolvedValueOnce(move({ kind: 'folder', app: '', plan: plan({ appStops: ['Radarr'], repoints: [{ app: 'radarr', name: 'Radarr', mounts: [] }] }) }));
    render(<MovePlanDialog request={{ kind: 'app-files', app: 'lighthouse', destDisk: 'D1' }} onClose={vi.fn()} />);
    expect(await screen.findByText(problem)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Move Media stack instead' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(2));
    expect(api.planMove).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', folder: 'f9', destDisk: 'D1' }));
    expect(await screen.findByTestId('move-repoints')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Move Media stack instead' })).not.toBeInTheDocument();
  });
});
