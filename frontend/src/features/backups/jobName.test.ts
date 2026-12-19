/**
 * @file jobName.test.ts
 * @description The suggested backup name: what, where and how often, shortened when many things are picked, and empty until both a source and a place are chosen.
 */
import { describe, expect, it } from 'vitest';
import { folderName, suggestName } from './jobName';

const base = { apps: [], folders: [], settings: false, places: ['Seagate Backup+ 4 TB'], kind: 'daily' as const, time: '02:00' };

describe('suggestName', () => {
  it('says what goes where and how often', () => {
    expect(suggestName({ ...base, folders: ['Photos'] })).toBe('Photos to Seagate Backup+ 4 TB, nightly');
    expect(suggestName({ ...base, apps: ['Immich'], settings: true, time: '12:00', kind: 'weekly' })).toBe('Immich and Yard settings to Seagate Backup+ 4 TB, weekly');
  });
  it('shortens long lists and many places, and is empty without a source or a place', () => {
    expect(suggestName({ ...base, apps: ['A', 'B', 'C', 'D'], places: ['x', 'y'], time: '12:00' })).toBe('A, B and 2 more to 2 places, daily');
    expect(suggestName(base)).toBe('');
    expect(suggestName({ ...base, apps: ['A'], places: [] })).toBe('');
  });
  it('names a folder by its last piece when the map does not know it', () => {
    expect(folderName(null, '/srv/photos')).toBe('Photos');
  });
});
