/**
 * @file filesMoveTargets.test.ts
 * @description Where an app's files can go: any attached, mounted disk for files other than the one they are on, the system disk included; nothing when the files' disk is not known.
 */
import { describe, expect, it } from 'vitest';
import type { App, Disk, StorageMap } from '@/api';
import { filesDiskSerial } from './moveRequests';
import { filesMoveTargets } from './storageMapText';

const disk = (patch: object) => ({ serial: 'X', name: 'x', role: 'data', use: ['files'], attached: true, mounted: true, parts: [], ...patch });
const map = (disks: object[]) => ({ disks, summary: { sentence: '', worst: 'covered' } }) as unknown as StorageMap;

describe('filesMoveTargets', () => {
  const m = map([disk({ serial: 'SYS', name: 'system', role: 'system', use: ['apps', 'files'] }), disk({ serial: 'D1', name: 'data1' }), disk({ serial: 'D2', name: 'data2', use: ['apps'] }), disk({ serial: 'D3', name: 'data3', mounted: false }), disk({ serial: 'D4', name: 'usb', role: 'backup' })]);

  it('lists the other mounted Files disks, the system disk included', () => {
    expect(filesMoveTargets(m, 'D1').map((d) => d.name)).toEqual(['system']);
    expect(filesMoveTargets(m, 'SYS').map((d) => d.name)).toEqual(['data1']);
  });

  it('offers nothing when the disk of the files is not known', () => {
    expect(filesMoveTargets(m, null)).toEqual([]);
    expect(filesMoveTargets(null, 'D1')).toEqual([]);
  });
});

describe('filesDiskSerial', () => {
  const disks = [{ serial: 'SYS', mount: '/', attached: true }, { serial: 'D1', mount: '/mnt/data1', attached: true }] as unknown as Disk[];
  const app = (source: string) => ({ containers: [{ files: ['/data/books'], mounts: [{ type: 'bind', source, destination: '/data/books' }] }] }) as unknown as App;

  it('finds the disk the labelled files folder is on', () => {
    expect(filesDiskSerial(app('/mnt/data1/apps/x/books'), disks)).toBe('D1');
    expect(filesDiskSerial(app('/srv/yard/apps/x/books'), disks)).toBe('SYS');
  });

  it('is null for an app without the label', () => {
    expect(filesDiskSerial({ containers: [{ mounts: [] }] } as unknown as App, disks)).toBeNull();
  });
});
