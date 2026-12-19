/**
 * @file disksApi.test.ts
 * @description The wizard's disks client against stubbed disk calls: which disks it lists, that formatting asks for the erase token with the typed word before the setup job, that keeping files mounts and never erases.
 */
import { describe, expect, it, vi } from 'vitest';
import { ClientResponseError } from 'pocketbase';
import { createDisksClient, freeName, type DiskCalls } from './disksApi';
import type { Disk, DiskDetail } from './storageApi';

function disk(over: Partial<Disk>): Disk {
  return {
    id: '', serial: 'S1', name: '', model: 'Model', path: '/dev/sdb', kind: 'HDD', size: 1000, role: '', use: [], suggestedUse: [], useHint: '', mount: '', fs: '', uuid: '', attached: true, mounted: false,
    new: true, hasData: false, ejected: false, managed: false, usage: null, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: true,
    temperature: null, powerOnHours: 0, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...over,
  };
}

function detail(d: Disk): DiskDetail {
  return { ...d, smart: null, baseline: null, schedule: null, folders: [], apps: [], appsKnown: true };
}

function setup(disks: Disk[]) {
  const calls = {
    listDisks: vi.fn().mockResolvedValue({ disks, summary: { used: 0, size: 0, disks: disks.length, new: 1 }, smartMissing: false, checkedAt: '' }),
    getDisk: vi.fn().mockImplementation(async (serial: string) => detail(disks.find((d) => d.serial === serial) as Disk)),
    requestEraseToken: vi.fn().mockResolvedValue({ token: 'tok-1' }),
    setupDisk: vi.fn().mockResolvedValue({ jobId: 'j1' }),
    ignoreDisk: vi.fn().mockResolvedValue(undefined),
    setDiskUse: vi.fn().mockResolvedValue({}),
    waitForJob: vi.fn().mockResolvedValue(undefined),
  } satisfies DiskCalls;
  return { calls, client: createDisksClient(calls) };
}

const SYSTEM = disk({ serial: 'SYS', role: 'system', new: false, name: 'system', mount: '/' });

describe('wizard disks client', () => {
  it('lists the system disk and the disks nobody decided about, addressed by serial', async () => {
    const { client } = setup([SYSTEM, disk({ serial: 'NEW', hasData: true, fs: 'ext4' }), disk({ serial: 'DONE', role: 'data', new: false, name: 'data1' })]);
    const list = await client.list();
    expect(list?.map((d) => [d.id, d.system])).toEqual([['SYS', true], ['NEW', false]]);
  });

  it('reads a missing disks API as null', async () => {
    const { calls, client } = setup([]);
    calls.listDisks.mockRejectedValue(new ClientResponseError({ status: 404, response: {} }));
    expect(await client.list()).toBeNull();
  });

  it('formats with the erase token for the typed word, then waits for the job', async () => {
    const { calls, client } = setup([SYSTEM, disk({ serial: 'NEW', hasData: true, partitions: [{ path: '/dev/sdb1', fs: 'ntfs', label: '', size: 1, mountpoints: [], usable: false }] })]);
    await client.apply('NEW', 'format', { fs: 'xfs', confirm: 'erase' });
    expect(calls.requestEraseToken).toHaveBeenCalledWith('NEW', 'erase');
    expect(calls.setupDisk).toHaveBeenCalledWith('NEW', { mode: 'format', name: 'data1', fs: 'xfs', role: 'data', confirm: 'tok-1' });
    expect(calls.requestEraseToken.mock.invocationCallOrder[0]).toBeLessThan(calls.setupDisk.mock.invocationCallOrder[0] as number);
    expect(calls.waitForJob).toHaveBeenCalledWith('j1');
  });

  it('sends what a data disk is for with the setup, and never for a backup disk', async () => {
    const { calls, client } = setup([SYSTEM, disk({ serial: 'NEW', hasData: false })]);
    await client.apply('NEW', 'format', { use: ['files'] });
    expect(calls.setupDisk).toHaveBeenCalledWith('NEW', expect.objectContaining({ role: 'data', use: ['files'] }));
    await client.apply('NEW', 'backup', { use: ['files'] });
    expect(calls.setupDisk).toHaveBeenLastCalledWith('NEW', expect.not.objectContaining({ use: expect.anything() }));
  });

  it('changes the use of a disk that is already set up', async () => {
    const { calls, client } = setup([SYSTEM]);
    await client.setUse('SYS', ['apps', 'files']);
    expect(calls.setDiskUse).toHaveBeenCalledWith('SYS', ['apps', 'files']);
  });

  it('keeps the files by mounting, and never asks for an erase token', async () => {
    const part = { path: '/dev/sdb1', fs: 'ext4', label: 'old', size: 1, mountpoints: [], usable: true };
    const { calls, client } = setup([SYSTEM, disk({ serial: 'NEW', hasData: true, partitions: [part] })]);
    await client.apply('NEW', 'keep');
    expect(calls.requestEraseToken).not.toHaveBeenCalled();
    expect(calls.setupDisk).toHaveBeenCalledWith('NEW', { mode: 'mount', name: 'data1', role: 'data', partition: '/dev/sdb1' });
  });

  it('uses a blank disk for backups by formatting it, and a disk with files by mounting it', async () => {
    const blank = setup([SYSTEM, disk({ serial: 'B' })]);
    await blank.client.apply('B', 'backup');
    expect(blank.calls.requestEraseToken).toHaveBeenCalledWith('B', '');
    expect(blank.calls.setupDisk).toHaveBeenCalledWith('B', expect.objectContaining({ mode: 'format', role: 'backup', name: 'backup1' }));

    const part = { path: '/dev/sdc1', fs: 'ext4', label: '', size: 1, mountpoints: [], usable: true };
    const files = setup([SYSTEM, disk({ serial: 'F', hasData: true, partitions: [part] })]);
    await files.client.apply('F', 'backup');
    expect(files.calls.requestEraseToken).not.toHaveBeenCalled();
    expect(files.calls.setupDisk).toHaveBeenCalledWith('F', { mode: 'mount', name: 'backup1', role: 'backup', partition: '/dev/sdc1' });
  });

  it('refuses to guess for a disk with files it cannot use', async () => {
    const { calls, client } = setup([SYSTEM, disk({ serial: 'X', hasData: true })]);
    await expect(client.apply('X', 'keep')).rejects.toThrow(/cannot use/);
    await expect(client.apply('X', 'backup')).rejects.toThrow(/cannot use/);
    expect(calls.requestEraseToken).not.toHaveBeenCalled();
  });

  it('leaves a disk alone by telling the server not now', async () => {
    const { calls, client } = setup([SYSTEM, disk({ serial: 'NEW' })]);
    await client.apply('NEW', 'ignore');
    expect(calls.ignoreDisk).toHaveBeenCalledWith('NEW', true);
    expect(calls.setupDisk).not.toHaveBeenCalled();
  });

  it('picks the first free name', () => {
    expect(freeName('data', ['data1', 'data3'])).toBe('data2');
    expect(freeName('backup', [])).toBe('backup1');
  });
});
