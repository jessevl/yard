/**
 * @file diskGroups.test.ts
 * @description The joins of the Disks page: parts in the card's groups, which places no backup protects, where new things go with what is on them, the totals of the server, what a backup disk holds and "2 hours ago".
 */
import { describe, expect, it } from 'vitest';
import type { BackupsOverview, Disk, MapDisk, MapPart, StorageMap } from '@/api';
import { formatBytes } from '@/lib/format';
import { agoText, backupHold, groupParts, layersOf, serverTotals, unprotectedPlaces, wherePlaces } from './diskGroups';

const covered = { state: 'covered' as const, jobs: [], last: null };
const part = (p: Partial<MapPart>): MapPart => ({ kind: 'folder', ref: 'x', label: 'X', apps: [], path: '/x', bytes: 1e9, backup: covered, ...p });
const mapDisk = (p: Partial<MapDisk>): MapDisk => ({ serial: 'S', name: 'data1', role: 'data', use: ['files'], bytes: 8e12, free: 4e12, attached: true, mounted: true, parts: [], ifLost: '', ...p });

describe('groupParts', () => {
  it('splits app data from apps’ files by role and keeps folders, shares and the rest apart', () => {
    const g = groupParts({ use: ['apps', 'files'], parts: [part({ kind: 'app', role: 'data' }), part({ kind: 'app', role: 'files' }), part({ kind: 'share' }), part({ kind: 'folder' }), part({ kind: 'other' })] });
    expect([g.appData.length, g.appFiles.length, g.folders.length, g.other.length]).toEqual([1, 1, 2, 1]);
  });
});

describe('places', () => {
  const sys = mapDisk({ serial: 'SYS', name: 'system', role: 'system', use: ['apps'], parts: [part({ kind: 'app', role: 'data', bytes: 4e8 }), part({ kind: 'app', role: 'data', bytes: 8e8 })] });
  const d1 = mapDisk({ parts: [part({ kind: 'app', role: 'files', bytes: 1e9 }), part({ backup: { state: 'uncovered', jobs: [], last: null }, bytes: 2e9 }), part({ backup: { state: 'skipped', jobs: [], last: null } })] });
  const map: StorageMap = { disks: [sys, d1, mapDisk({ serial: 'B', name: 'backup-usb', role: 'backup', use: [] })], summary: { sentence: '', worst: 'covered' } };

  it('says where new app data and files go and what is on them; skipped by choice is not a missing backup', () => {
    const p = wherePlaces(map, formatBytes);
    expect(p.appData).toMatchObject({ names: ['system'], detail: '2 apps · 1.2 GB', unprotected: 0 });
    expect(p.files).toMatchObject({ names: ['data1'], detail: '1 app, 2 folders · 4 GB', unprotected: 1 });
    expect(unprotectedPlaces(map)).toBe(1);
  });
});

describe('serverTotals and layers', () => {
  it('adds the disks that are set up and measured, and sums the kinds over their maps', () => {
    const disk = (serial: string, used: number, size: number, extra: Partial<Disk> = {}) => ({ serial, role: 'data', new: false, attached: true, usage: { used, size }, ...extra }) as Disk;
    const map: StorageMap = { disks: [mapDisk({ serial: 'A', bytes: 8e12, parts: [part({ bytes: 3e12 })] }), mapDisk({ serial: 'B', bytes: 4e12, parts: [part({ bytes: 1e12 })] })], summary: { sentence: '', worst: 'covered' } };
    const t = serverTotals([disk('A', 3e12, 8e12), disk('B', 1e12, 4e12), disk('N', 0, 0, { new: true, usage: null })], map);
    expect(t).toMatchObject({ total: 12e12, used: 4e12, disks: 2 });
    expect(t.segments).toEqual([{ kind: 'files', label: 'Files', bytes: 4e12 }]);
    expect(layersOf(map.disks[0])).toEqual([{ kind: 'files', percent: 37.5 }]);
  });
});

describe('backupHold and agoText', () => {
  const overview = {
    destinations: [{ id: 'd1', config: { diskSerial: 'B' }, usage: { snapshots: 31 } }],
    jobs: [{ status: { destinations: [{ destination: 'd1', lastSuccess: { finishedAt: '2026-11-09T03:10:00Z' } }] } }],
  } as unknown as BackupsOverview;

  it('counts the snapshots of destinations on the disk and finds the newest run', () => {
    expect(backupHold(['B'], overview)).toMatchObject({ snapshots: 31, last: { finishedAt: '2026-11-09T03:10:00Z' } });
    expect(backupHold(['Z'], overview)).toBeNull();
    expect(backupHold(['B'], null)).toBeNull();
  });

  it('says how long ago', () => {
    const now = new Date('2026-11-09T12:00:00Z');
    expect(agoText('2026-11-09T11:59:00Z', now)).toBe('just now');
    expect(agoText('2026-11-09T10:00:00Z', now)).toBe('2 hours ago');
    expect(agoText('2026-11-06T12:00:00Z', now)).toBe('3 days ago');
    expect(agoText('', now)).toBe('');
  });
});

describe('an app’s piece of a shared folder', () => {
  const folder = part({ kind: 'folder', ref: 'f9', label: 'Media stack', bytes: 6e11 });
  const reel = part({ kind: 'app', role: 'files', ref: 'reel', label: 'Reel', bytes: 5e11, inFolder: { id: 'f9', name: 'Media stack' }, backup: { state: 'uncovered', jobs: [], last: null } });
  const disk = mapDisk({ parts: [folder, reel] });

  it('is listed apart and adds nothing to a size, a bar or the missing backups', () => {
    const g = groupParts(disk);
    expect([g.appFiles.length, g.inFolders.length, g.folders.length]).toEqual([0, 1, 1]);
    expect(wherePlaces({ disks: [disk], summary: { sentence: '', worst: 'covered' } }, formatBytes).files.detail).toBe('1 folder · 600 GB');
    expect(unprotectedPlaces({ disks: [disk], summary: { sentence: '', worst: 'covered' } })).toBe(0);
    expect(layersOf(disk)).toEqual([{ kind: 'files', percent: (6e11 / 8e12) * 100 }]);
  });
});
