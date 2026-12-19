/**
 * @file backupsApi.test.ts
 * @description The backups client: the paths and bodies it sends, the wizard's `recoveryKey()` (the key object, null on 404, other errors pass through), and downloads that carry the token in a header and take the file name from the answer.
 */
import { ClientResponseError } from 'pocketbase';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { backupsClient, openDownload, prepareDownload, restoreFiles, runJob, saveDestination } from './backupsApi';
import { pb } from './client';

beforeEach(() => pb.authStore.save('tok', null));
afterEach(() => {
  pb.authStore.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('backupsClient().recoveryKey', () => {
  it('returns the key object', async () => {
    const answer = { key: 'ABCDE-FGHIJ', confirmedAt: null, cloudDestinations: 1, warning: 'w' };
    const send = vi.spyOn(pb, 'send').mockResolvedValue(answer);
    expect(await backupsClient().recoveryKey()).toEqual(answer);
    expect(send).toHaveBeenCalledWith('/api/yard/backups/recovery-key', { method: 'GET' });
  });

  it('confirms the key by POST', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ confirmedAt: 'now' });
    await backupsClient().confirmRecoveryKey();
    expect(send).toHaveBeenCalledWith('/api/yard/backups/recovery-key/confirm', { method: 'POST' });
  });

  it('is null on 404 and rethrows anything else', async () => {
    vi.spyOn(pb, 'send').mockRejectedValueOnce(new ClientResponseError({ status: 404, response: { message: 'none' } }));
    expect(await backupsClient().recoveryKey()).toBeNull();
    vi.spyOn(pb, 'send').mockRejectedValueOnce(new ClientResponseError({ status: 500, response: { message: 'broken' } }));
    await expect(backupsClient().recoveryKey()).rejects.toThrow();
  });
});

describe('requests', () => {
  it('creates and changes a destination on the right paths', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({});
    await saveDestination({ name: 'Disk', kind: 'local', config: { path: '/mnt/b' } });
    await saveDestination({ name: 'Disk', config: { path: '/mnt/b' } }, 'd 1');
    expect(send).toHaveBeenNthCalledWith(1, '/api/yard/backups/destinations', { method: 'POST', body: { name: 'Disk', kind: 'local', config: { path: '/mnt/b' } } });
    expect(send).toHaveBeenNthCalledWith(2, '/api/yard/backups/destinations/d%201', { method: 'PUT', body: { name: 'Disk', config: { path: '/mnt/b' } } });
  });

  it('runs a backup and restores files with the confirmation', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ jobId: 'j' });
    await runJob('b1', ['d1']);
    await restoreFiles({ destination: 'd1', snapshot: 's1', paths: ['/a'], confirm: 'overwrite' });
    expect(send).toHaveBeenNthCalledWith(1, '/api/yard/backups/jobs/b1/run', { method: 'POST', body: { destinations: ['d1'] } });
    expect(send).toHaveBeenNthCalledWith(2, '/api/yard/backups/restore/files', { method: 'POST', body: { destination: 'd1', snapshot: 's1', paths: ['/a'], confirm: 'overwrite' } });
  });
});

describe('downloads', () => {
  it('asks for a one-time link and hands it to the browser, without reading the bytes', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ url: '/api/yard/backups/downloads/t1', name: 'family.zip', size: 0, folder: true, expires: '' });
    const ticket = await prepareDownload({ destination: 'd1', snapshot: 's1', path: '/mnt/data/family' });
    expect(send).toHaveBeenCalledWith('/api/yard/backups/downloads', { method: 'POST', body: { destination: 'd1', snapshot: 's1', path: '/mnt/data/family' } });
    const clicked: HTMLAnchorElement[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push(this);
    });
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    openDownload(ticket.url);
    expect(clicked).toHaveLength(1);
    expect(clicked[0]?.getAttribute('href')).toContain('/api/yard/backups/downloads/t1');
    expect(clicked[0]?.hasAttribute('download')).toBe(true);
    expect(fetch).not.toHaveBeenCalled();
    expect(document.querySelector('a[download]')).toBeNull();
    click.mockRestore();
  });
});
