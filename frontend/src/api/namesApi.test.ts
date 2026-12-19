/**
 * @file namesApi.test.ts
 * @description The restore-by-name client: the paths and queries it sends.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getNames, listNames, restoreNames } from './namesApi';
import { pb } from './client';

beforeEach(() => pb.authStore.save('tok', null));
afterEach(() => {
  pb.authStore.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('requests', () => {
  it('asks for names, the folder listing and the restore on the right paths', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({});
    await getNames('d 1', 's1');
    await listNames('d1', 's1', { workspace: 'w1', dir: 'Docs/Tax returns', trash: true });
    await listNames('d1', 's1', { workspace: 'w1' });
    await restoreNames({ destination: 'd1', snapshot: 's1', workspace: 'w1', paths: ['Docs'], target: '/mnt/out' });
    expect(send).toHaveBeenNthCalledWith(1, '/api/yard/backups/destinations/d%201/restore-points/s1/names', { method: 'GET' });
    expect(send).toHaveBeenNthCalledWith(2, '/api/yard/backups/destinations/d1/restore-points/s1/names/list', { method: 'GET', query: { workspace: 'w1', dir: 'Docs/Tax returns', trash: '1' } });
    expect(send).toHaveBeenNthCalledWith(3, '/api/yard/backups/destinations/d1/restore-points/s1/names/list', { method: 'GET', query: { workspace: 'w1', dir: '', trash: '0' } });
    expect(send).toHaveBeenNthCalledWith(4, '/api/yard/backups/restore/names', { method: 'POST', body: { destination: 'd1', snapshot: 's1', workspace: 'w1', paths: ['Docs'], target: '/mnt/out' } });
  });
});
