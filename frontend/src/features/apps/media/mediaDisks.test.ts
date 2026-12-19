/**
 * @file mediaDisks.test.ts
 * @description The media setup's disk choices: which disks can be chosen, each reason a disk cannot, the one-disk rule once media apps exist, and what is preselected.
 */
import { describe, expect, it } from 'vitest';
import type { MapDisk, StorageMap } from '@/api';
import { existingTreeDisk, initialDisk, mediaChoices, ONE_DISK, suggestedDisk } from './mediaDisks';
import { data1, media, mediaList } from './mediaFixtures';

const disk = (serial: string, extra: Partial<MapDisk> = {}): MapDisk => ({
  serial,
  name: serial.toLowerCase(),
  role: 'data',
  use: ['files'],
  bytes: 4e12,
  free: 3e12,
  attached: true,
  mounted: true,
  parts: [],
  ifLost: '',
  ...extra,
});
const mapOf = (...disks: MapDisk[]): StorageMap => ({ disks, summary: { sentence: '', worst: 'covered' } });
const reasons = (map: StorageMap, existing: string | null) => Object.fromEntries(mediaChoices(map, existing).map((c) => [c.disk.serial, c.reason]));

describe('mediaChoices', () => {
  const map = mapOf(
    disk('S1', { role: 'system', use: ['apps'] }),
    disk('S2'),
    disk('S3', { role: 'backup', use: [] }),
    disk('S4', { attached: false }),
    disk('S5', { mounted: false }),
    disk('S6', { use: ['apps', 'files'] }),
  );

  it('lets disks set up for files be chosen and says why the others cannot', () => {
    expect(reasons(map, null)).toEqual({
      S1: 'Not set up for files',
      S2: null,
      S3: "Only for Yard's backups",
      S4: 'Not connected',
      S5: 'Not ready',
      S6: null,
    });
    // The ones that can be chosen come first.
    expect(mediaChoices(map, null).map((c) => c.disk.serial).slice(0, 2)).toEqual(['S2', 'S6']);
  });

  it('keeps downloads and the library on the disk their tree is on once media apps exist', () => {
    expect(reasons(map, 'S6')).toMatchObject({ S2: ONE_DISK, S6: null, S1: ONE_DISK, S3: "Only for Yard's backups" });
  });
});

describe('the disk that is preselected', () => {
  const choices = mediaChoices(mapOf(disk('S2'), disk('S6'), disk('S1', { role: 'system', use: ['apps'] })), null);

  it('is the one Yard would pick today, else the first that can be chosen', () => {
    expect(initialDisk(choices, null, 'S6')).toBe('S6');
    expect(initialDisk(choices, null, 'S1')).toBe('S2');
    expect(initialDisk(choices, null, null)).toBe('S2');
    expect(initialDisk([], null, 'S6')).toBe('');
  });

  it('reads the suggestion from the apps to set up and the tree from the installed ones', () => {
    expect(suggestedDisk(mediaList(), ['sabnzbd'])).toBe(data1.serial);
    expect(suggestedDisk([media('sabnzbd', { placement: { state: data1, files: null } })], ['sabnzbd'])).toBe(data1.serial);
    expect(existingTreeDisk(mediaList())).toBeNull();
    expect(existingTreeDisk(mediaList(['sabnzbd']))).toBe(data1.serial);
  });
});
