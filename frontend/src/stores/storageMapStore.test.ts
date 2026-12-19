/**
 * @file storageMapStore.test.ts
 * @description Cards that ask for the storage map in the same moment share one read; a request that comes later gets its own.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const getStorageMap = vi.fn();
vi.mock('@/api', () => ({ getStorageMap: () => getStorageMap(), requestErrorMessage: (_e: unknown, fallback: string) => fallback }));

import { useStorageMapStore } from './storageMapStore';

beforeEach(() => getStorageMap.mockReset().mockResolvedValue({ disks: [] }));

describe('storage map store', () => {
  it('reads once for loads in the same moment', async () => {
    await Promise.all([useStorageMapStore.getState().load(), useStorageMapStore.getState().load(), useStorageMapStore.getState().load()]);
    expect(getStorageMap).toHaveBeenCalledTimes(1);
  });

  it('reads again for a load after the read has started', async () => {
    const first = useStorageMapStore.getState().load();
    await Promise.resolve();
    await Promise.resolve();
    const second = useStorageMapStore.getState().load();
    await Promise.all([first, second]);
    expect(getStorageMap).toHaveBeenCalledTimes(2);
  });
});
