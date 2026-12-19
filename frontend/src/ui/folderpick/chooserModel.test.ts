/**
 * @file chooserModel.test.ts
 * @description The folder chooser's words and paths: the default restore folder name, one level names, the target from a folder and a name, the path below a mount, and the Yard folder a path lies in (the deepest one).
 */
import { describe, expect, it } from 'vitest';
import { backupDisk, dataDisk, mapOf, spareDisk, systemDisk } from '@/features/apps/storage/storageFixtures';
import { cleanFolderName, defaultRestoreName, holderOf, relOnMount, targetOf } from './chooserModel';

describe('names and targets', () => {
  it('names the default folder by day, month and year', () => {
    expect(defaultRestoreName(new Date(2026, 11, 8))).toBe('Restored 8 Dec 2026');
    expect(defaultRestoreName(new Date(2027, 8, 21))).toBe('Restored 21 Sep 2027');
  });

  it('keeps a typed name to one level', () => {
    expect(cleanFolderName('  a/b\\c  ')).toBe('a-b-c');
    expect(cleanFolderName('..hidden')).toBe('hidden');
  });

  it('puts the files in a new folder inside the picked one, or in the folder itself without a name', () => {
    expect(targetOf('/mnt/data1/photos', 'Restored 8 Dec 2026')).toBe('/mnt/data1/photos/Restored 8 Dec 2026');
    expect(targetOf('/mnt/data1/photos/', '')).toBe('/mnt/data1/photos');
    expect(targetOf('', 'x')).toBe('');
  });

  it('gives the path below a mount for the browse endpoint', () => {
    expect(relOnMount('/mnt/data1/photos/2024', '/mnt/data1')).toBe('photos/2024');
    expect(relOnMount('/mnt/data1', '/mnt/data1/')).toBe('');
    expect(relOnMount('/srv/data/x', '/')).toBe('srv/data/x');
    expect(relOnMount('/mnt/data10/x', '/mnt/data1')).toBeNull();
  });
});

describe('holderOf', () => {
  const map = mapOf(systemDisk, dataDisk, spareDisk, backupDisk);
  const folder = dataDisk.parts.find((p) => p.kind === 'share' || p.kind === 'folder');
  it('finds the Yard folder a path lies in and the names below it', () => {
    if (!folder) throw new Error('fixture has no folder');
    const h = holderOf(map, `${folder.path}/2024/Restored 8 Dec 2026`);
    expect(h).toMatchObject({ name: folder.label, abs: folder.path, disk: dataDisk.name, below: ['2024', 'Restored 8 Dec 2026'] });
  });
  it('knows nothing of a place Yard has no folder for', () => {
    expect(holderOf(map, '/media/usb/restore')).toBeNull();
    expect(holderOf(null, '/x')).toBeNull();
  });
});
