/**
 * @file moveChoices.test.ts
 * @description The move dialog's disk choices and their reasons: the disk the data is on ("They are here now" / "It is here now"), the backup disk, a disk not set up for the use, one that is away or not ready; usable disks come first. Also the move-back request and the words for what a disk is for.
 */
import { describe, expect, it } from 'vitest';
import type { MapDisk, Move, StorageMap } from '@/api';
import { choicesFor, moveBackRequest, sentence, usesText } from './moveChoices';

const disk = (serial: string, role: string, use: string[], extra: Partial<MapDisk> = {}) => ({ serial, name: serial.toLowerCase(), role, use, bytes: 1, free: 1, attached: true, mounted: true, parts: [], ifLost: '', ...extra }) as unknown as MapDisk;
const map = (...disks: MapDisk[]) => ({ disks, summary: { sentence: '', worst: 'covered' } }) as unknown as StorageMap;

describe('choicesFor', () => {
  const m = map(disk('SYS', 'system', ['apps', 'files']), disk('D1', 'data', ['files']), disk('B1', 'backup', ['backup']), disk('A1', 'data', ['apps']), disk('X1', 'data', ['files'], { attached: false }), disk('X2', 'data', ['files'], { mounted: false }));

  it('lists usable disks first and gives each other disk its reason, for files', () => {
    const reasons = Object.fromEntries(choicesFor('app-files', m, 'SYS').map((c) => [c.disk.serial, c.reason]));
    expect(reasons).toEqual({ D1: null, SYS: 'They are here now', B1: "Only for Yard's backups", A1: 'Not set up for files', X1: 'Not connected', X2: 'Not ready' });
    expect(choicesFor('app-files', m, 'SYS')[0]?.disk.serial).toBe('D1');
  });

  it('wants an Apps disk for app data', () => {
    const reasons = Object.fromEntries(choicesFor('app-state', m, 'SYS').map((c) => [c.disk.serial, c.reason]));
    expect(reasons.A1).toBeNull();
    expect(reasons.SYS).toBe('It is here now');
    expect(reasons.D1).toBe('Not set up for app data');
  });

  it('is empty without a map', () => {
    expect(choicesFor('app-files', null, null)).toEqual([]);
  });
});

describe('words and requests', () => {
  it('says what a disk is for', () => {
    expect(usesText({ use: ['apps', 'files'] })).toBe('For app data and files');
    expect(usesText({ use: ['files'] })).toBe('For files');
    expect(usesText({ use: ['apps'] })).toBe('For app data');
    expect(usesText({ use: [] })).toBe('Not set up');
    expect(sentence('about 6 minutes')).toBe('About 6 minutes');
  });

  it('moves back to the disk the data came from', () => {
    expect(moveBackRequest({ kind: 'app-files', app: 'lighthouse', sourceDisk: 'D1' } as Move)).toEqual({ kind: 'app-files', app: 'lighthouse', destDisk: 'D1' });
    expect(moveBackRequest({ kind: 'app-state', app: 'lighthouse', sourceDisk: 'S1' } as Move)).toEqual({ kind: 'app-state', app: 'lighthouse', destDisk: 'S1' });
  });
});
