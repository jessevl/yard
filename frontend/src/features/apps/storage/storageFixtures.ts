/**
 * @file storageFixtures.ts
 * @description An app, a storage map and the API mock list the tests of the app's Storage screens share: Harbour with its app data on the system disk, its files on data1, a spare Apps disk and a backup disk.
 * Used by: the tests of the Storage tiles, panel section, Settings card and folder picker.
 */
import type { App, StorageMap } from '@/api';

export const labelledApp = {
  slug: 'harbour',
  name: 'Harbour',
  containers: [
    {
      files: ['/books'],
      mounts: [
        { type: 'bind', source: '/srv/yard/apps/harbour/data', destination: '/config', rw: true },
        { type: 'bind', source: '/mnt/data1/yard/apps/harbour/books', destination: '/books', rw: true },
        { type: 'volume', name: 'harbour_db', source: 'harbour_db', destination: '/var/lib/db', rw: true },
      ],
    },
  ],
} as unknown as App;

export const plainApp = { slug: 'harbour', name: 'Harbour', containers: [{ mounts: [{ type: 'bind', source: '/srv/yard/apps/harbour/data', destination: '/config', rw: true }] }] } as unknown as App;

const backup = (state: string, last: string | null = null) => ({ state, jobs: [], last });

export const systemDisk = {
  serial: 'SYS', name: 'system', role: 'system', use: ['apps'], bytes: 5e11, free: 3e11, attached: true, mounted: true, ifLost: '',
  parts: [{ kind: 'app', role: 'data', ref: 'harbour', label: 'Harbour', apps: ['Harbour'], path: '/srv/yard/apps/harbour/data', bytes: 210e6, backup: backup('covered', '2026-11-08T03:10:00Z') }],
};
export const dataDisk = {
  serial: 'D1', name: 'data1', role: 'data', use: ['files'], bytes: 8e12, free: 2.7e12, attached: true, mounted: true, ifLost: '',
  parts: [
    { kind: 'app', role: 'files', ref: 'harbour', label: 'Harbour', apps: ['Harbour'], path: '/mnt/data1/yard/apps/harbour/books', bytes: 38e9, backup: backup('uncovered') },
    { kind: 'share', ref: 'photos', label: 'Photos', apps: [], path: '/mnt/data1/Photos', bytes: 2.1e12, backup: backup('covered') },
  ],
};
export const spareDisk = { serial: 'D2', name: 'data2', role: 'data', use: ['files'], bytes: 4e12, free: 2.1e12, attached: true, mounted: true, ifLost: '', parts: [{ kind: 'folder', ref: 'archive', label: 'Archive', apps: [], path: '/mnt/data2/Archive', bytes: 1.1e12, backup: backup('uncovered') }] };
export const backupDisk = { serial: 'B1', name: 'backup-usb', role: 'backup', use: ['backup'], bytes: 2e12, free: 1e12, attached: true, mounted: true, ifLost: '', parts: [] };

export function mapOf(...disks: object[]): StorageMap {
  return { disks, summary: { sentence: '', worst: 'covered' } } as unknown as StorageMap;
}

export const disksList = {
  disks: [
    { id: 'a', serial: 'SYS', name: 'system', role: 'system', kind: 'NVMe', size: 5e11, use: ['apps'], mount: '/', attached: true, mounted: true, ejected: false, usage: { size: 5e11, used: 2e11 } },
    { id: 'b', serial: 'D1', name: 'data1', role: 'data', kind: 'HDD', size: 8e12, use: ['files'], mount: '/mnt/data1', attached: true, mounted: true, ejected: false, usage: { size: 8e12, used: 5.3e12 } },
    { id: 'c', serial: 'D2', name: 'data2', role: 'data', kind: 'HDD', size: 4e12, use: ['files'], mount: '/mnt/data2', attached: true, mounted: true, ejected: false, usage: { size: 4e12, used: 1.9e12 } },
  ],
  summary: { used: 0, size: 0, disks: 3, new: 0 },
  smartMissing: false,
  checkedAt: '',
};
