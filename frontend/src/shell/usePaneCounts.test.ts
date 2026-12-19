/**
 * @file usePaneCounts.test.ts
 * @description The Containers count in the Apps pane is the Containers list's own count, not system df's.
 */
import { renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DFRow, DockerPages } from '@/api';
import type { BackupJob } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useAppsStore } from '@/stores/appsStore';
import { useDockerStore } from '@/stores/dockerStore';
import { move } from '@/lib/moveFixtures';
import { useMovesStore } from '@/stores/movesStore';
import { backupsNeedingAttention, usePaneCounts } from './usePaneCounts';

const api = vi.hoisted(() => ({ listDisks: vi.fn(), listFolders: vi.fn(), listMoves: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

describe('usePaneCounts', () => {
  beforeEach(() => {
    const row: DFRow = { count: 20, active: 3, size: 0, reclaimable: 0 };
    useAppsStore.setState({ list: { counts: { all: 2, updates: 0 } } as never });
    useDockerStore.setState({
      df: { containers: row, images: row, volumes: row } as never,
      pages: {
        containers: { containers: [], counts: { total: 18, running: 10, restarting: 0, stopped: 8 } },
        networks: { networks: [], counts: { total: 6, inUse: 2, unused: 4 } },
      } as Partial<DockerPages>,
    });
  });

  it('shows the list count for containers', () => {
    const { result } = renderHook(() => usePaneCounts('apps'));
    expect(result.current.containers).toBe(18);
    expect(result.current.networks).toBe(6);
  });

  it('counts enabled backups that failed or are overdue, and nothing when all is well', () => {
    const job = (status: string, enabled = true) => ({ enabled, status: { status } }) as unknown as BackupJob;
    expect(backupsNeedingAttention([job('succeeded'), job('failed'), job('waiting'), job('failed', false), job('warning')])).toBe(2);
    useBackupsStore.setState({ overview: { jobs: [job('failed'), job('succeeded')] } as never });
    expect(renderHook(() => usePaneCounts('backups')).result.current.backups).toBe(1);
    useBackupsStore.setState({ overview: { jobs: [job('succeeded')] } as never });
    expect(renderHook(() => usePaneCounts('backups')).result.current.backups).toBeUndefined();
  });
  it('counts the routes in the Network pane once they are loaded', () => {
    useNetworkStore.setState({ loaded: false, routes: [], yardHost: '' });
    expect(renderHook(() => usePaneCounts('network')).result.current.network).toBeUndefined();
    useNetworkStore.setState({ loaded: true, routes: [{ id: 'r1' }, { id: 'r2' }] as never });
    expect(renderHook(() => usePaneCounts('network')).result.current.network).toBe(2);
    // Yard's own name is listed as a row too, so the count includes it.
    useNetworkStore.setState({ loaded: true, routes: [], yardHost: 'home-server.local' });
    expect(renderHook(() => usePaneCounts('network')).result.current.network).toBe(1);
  });
  it('counts the running and queued moves at the Moves item, and nothing when none is', () => {
    api.listDisks.mockResolvedValue({ disks: [], summary: {}, smartMissing: false, checkedAt: '' });
    api.listFolders.mockResolvedValue([]);
    api.listMoves.mockResolvedValue([]);
    useMovesStore.setState({ moves: [move({ id: 'a', state: 'running' }), move({ id: 'b', state: 'queued' }), move({ id: 'c', state: 'done' })] });
    expect(renderHook(() => usePaneCounts('storage')).result.current.moves).toBe(2);
    useMovesStore.setState({ moves: [move({ id: 'c', state: 'done' })] });
    expect(renderHook(() => usePaneCounts('storage')).result.current.moves).toBeUndefined();
  });
});
