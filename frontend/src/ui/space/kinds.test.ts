/**
 * @file kinds.test.ts
 * @description How a storage-map disk folds into the four kinds of space: app parts by role, folders and shares as files, other by disk, a backup disk all backups; and the level of a disk by use.
 */
import { describe, expect, it } from 'vitest';
import type { MapDisk, MapPart } from '@/api';
import { segmentsOfDisk, spaceLevel } from './kinds';

const part = (patch: Partial<MapPart>): MapPart => ({ kind: 'app', ref: 'x', label: 'X', apps: [], path: '/p', bytes: 1, backup: { state: 'none', jobs: [], last: null }, ...patch });
const disk = (patch: Partial<MapDisk>): MapDisk => ({ serial: 's', name: 'data', role: 'data', use: ['apps', 'files'], bytes: 100, free: 40, attached: true, mounted: true, parts: [], ifLost: '', ...patch });

describe('segmentsOfDisk', () => {
  it('folds parts into app data, files and other, summing and labelling them', () => {
    const d = disk({ parts: [part({ role: 'data', bytes: 5 }), part({ role: 'files', bytes: 20 }), part({ kind: 'folder', bytes: 10 }), part({ kind: 'share', bytes: 5 }), part({ kind: 'other', bytes: 7 })] });
    expect(segmentsOfDisk(d)).toEqual([
      { kind: 'appData', label: 'App data', bytes: 5 },
      { kind: 'files', label: 'Files', bytes: 35 },
      { kind: 'other', label: 'Other', bytes: 7 },
    ]);
  });
  it("names the system disk's rest Ubuntu, Docker and other", () => {
    expect(segmentsOfDisk(disk({ role: 'system', parts: [part({ kind: 'other', bytes: 9 })] }))[0]?.label).toBe('Ubuntu, Docker and other');
  });
  it("falls back to the disk's use for an app part without a role, and counts unmeasured parts as nothing", () => {
    const d = disk({ use: ['files'], parts: [part({ bytes: 8 }), part({ kind: 'other', bytes: null })] });
    expect(segmentsOfDisk(d)).toEqual([{ kind: 'files', label: 'Files', bytes: 8 }]);
  });
  it('leaves out an app part that lies inside a folder: its bytes are the folder’s', () => {
    const d = disk({ parts: [part({ kind: 'folder', bytes: 10 }), part({ role: 'files', bytes: 6, inFolder: { id: 'f', name: 'Media stack' } })] });
    expect(segmentsOfDisk(d)).toEqual([{ kind: 'files', label: 'Files', bytes: 10 }]);
  });
  it('is all backups on a backup disk, for its used bytes', () => {
    expect(segmentsOfDisk(disk({ role: 'backup', parts: [part({ kind: 'other', bytes: 1 })] }))).toEqual([{ kind: 'backups', label: 'Backups', bytes: 60 }]);
    expect(segmentsOfDisk(disk({ role: 'backup', free: 100 }))).toEqual([]);
  });
});

describe('spaceLevel', () => {
  it('is normal under 80%, watch from 80, critical over 90', () => {
    expect([79, 80, 90, 91].map((u) => spaceLevel(u, 100))).toEqual(['normal', 'watch', 'watch', 'critical']);
    expect(spaceLevel(5, 0)).toBe('normal');
  });
});
