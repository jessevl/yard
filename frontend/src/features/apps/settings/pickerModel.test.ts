/**
 * @file pickerModel.test.ts
 * @description The folder picker's model: folders grouped by disk with the app's own parts named and noted, shares marked shared, the backup disk listed but off, the search over names and paths, what typed text stands for (a path or a Docker store; nothing for a path the list has), and how the button names the current choice.
 */
import { describe, expect, it } from 'vitest';
import { backupDisk, dataDisk, mapOf, spareDisk, systemDisk } from '../storage/storageFixtures';
import { currentOf, filterGroups, folderPath, groupsOf, typedChoice } from '@/ui/folderpick/pickerModel';

const app = { slug: 'harbour', name: 'Harbour' };
const map = mapOf(systemDisk, dataDisk, spareDisk, backupDisk);

describe('groupsOf', () => {
  const groups = groupsOf(map, app);
  it('groups the app’s own parts, folders and shares by disk', () => {
    const sys = groups.find((g) => g.disk.serial === 'SYS');
    expect(sys?.options).toEqual([expect.objectContaining({ name: "Harbour's app data", note: '', kind: 'appData' })]);
    expect(sys?.hint).toBe('Fast and small: best for app data, not for large files.');
    const d1 = groups.find((g) => g.disk.serial === 'D1');
    expect(d1?.options.map((o) => [o.name, o.note])).toEqual([["Harbour's files", "this app's files"], ['Photos', 'shared']]);
  });

  it('lists the backup disk but offers it nothing and says why', () => {
    const backup = groups.find((g) => g.disk.serial === 'B1');
    expect(backup).toMatchObject({ options: [], canCreate: false, blocked: "Only for Yard's backups" });
    expect(groups.find((g) => g.disk.serial === 'D2')?.canCreate).toBe(true);
  });

  it('leaves out other apps’ parts', () => {
    const other = { ...systemDisk, parts: [{ ...systemDisk.parts[0], ref: 'drift' }] };
    expect(groupsOf(mapOf(other), app)[0]?.options).toEqual([]);
  });
});

describe('search and typing', () => {
  const groups = groupsOf(map, app);
  it('keeps what matches a name or a path and drops the empty disks', () => {
    expect(filterGroups(groups, 'arch').map((g) => g.disk.serial)).toEqual(['D2']);
    expect(filterGroups(groups, '/mnt/data1').map((g) => g.disk.serial)).toEqual(['D1']);
    expect(filterGroups(groups, '')).toHaveLength(groups.length);
  });

  it('takes a typed path or a store name, but not a path the list already has', () => {
    expect(typedChoice('/mnt/elsewhere', groups)).toEqual({ source: '/mnt/elsewhere', kind: 'bind' });
    expect(typedChoice('harbour_db', groups)).toEqual({ source: 'harbour_db', kind: 'volume' });
    expect(typedChoice('./data', groups)?.kind).toBe('bind');
    expect(typedChoice('/mnt/data2/Archive', groups)).toBeNull();
    expect(typedChoice('  ', groups)).toBeNull();
  });

  it('turns a name into a folder path', () => {
    expect(folderPath(' My Photos & Videos ')).toBe('my-photos-videos');
  });
});

describe('currentOf', () => {
  const groups = groupsOf(map, app);
  it('names a listed folder with its disk, a store as app data on the system disk, and a typed path as it is', () => {
    expect(currentOf('/mnt/data2/Archive', 'bind', groups, map)).toMatchObject({ name: 'Archive', disk: { serial: 'D2' } });
    expect(currentOf('harbour_db', 'volume', groups, map)).toMatchObject({ name: 'harbour_db', path: 'Kept by Docker', disk: { serial: 'SYS' } });
    expect(currentOf('/mnt/data1/Photos/2026', 'bind', groups, map)).toMatchObject({ name: '2026', disk: { serial: 'D1' } });
    expect(currentOf('', 'bind', groups, map)).toBeNull();
  });
});
