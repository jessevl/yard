/**
 * @file appText.test.ts
 * @description Which disks an app's folders sit on, in words (the finished Remove sheet).
 */
import { describe, expect, it } from 'vitest';
import type { Disk, Mount } from '@/api';
import { keptWhere } from './appText';

const disk = (extra: Partial<Disk>): Disk => ({ serial: 's', name: 'data3', model: 'TOSHIBA HDWG480', size: 8001563222016, role: 'data', mount: '/mnt/data3', mounted: true, ...extra }) as Disk;
const bind = (source: string): Mount => ({ type: 'bind', source, destination: '/x', rw: true });

describe('keptWhere', () => {
  it('names the disk a folder is on, by the name the disks step gave it', () => {
    expect(keptWhere([bind('/mnt/data3/Mealie')], [disk({}), disk({ serial: 'sys', name: 'system', model: 'Samsung', role: 'system', mount: '/' })])).toBe('on 8 TB Toshiba');
  });
  it('says the system disk for a folder under /srv', () => {
    expect(keptWhere([bind('/srv/yard/apps/mealie/data')], [disk({}), disk({ serial: 'sys', name: 'system', role: 'system', mount: '/' })])).toBe('on the system disk');
  });
  it('falls back to the server', () => {
    expect(keptWhere([], [disk({})])).toBe('on this server');
  });
});
