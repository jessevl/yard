/**
 * @file pickerChoices.test.ts
 * @description The New backup picker's folder list: shares first, a folder once, sizes null while measuring, apps and other parts left out.
 */
import { describe, expect, it } from 'vitest';
import type { MapPart, StorageMap } from '@/api';
import { folderChoices } from './pickerChoices';

const part = (kind: MapPart['kind'], label: string, path: string, bytes: number | null): MapPart => ({ kind, ref: label, label, apps: [], path, bytes, state: bytes === null ? 'measuring' : undefined, backup: { state: 'uncovered', jobs: [], last: null } });

describe('folderChoices', () => {
  it('lists shares before folders with their disk and size', () => {
    const map = { disks: [{ serial: 'S', name: 'data1', role: 'data', use: [], bytes: 1, free: 1, attached: true, mounted: true, ifLost: '', parts: [part('folder', 'Games', '/mnt/data1/Games', 5), part('share', 'Photos', '/mnt/data1/Photos', null), part('app', 'Immich', '/x', 1), part('share', 'Photos', '/mnt/data1/Photos', 1)] }], summary: { sentence: '', worst: 'covered' } } as unknown as StorageMap;
    const out = folderChoices(map);
    expect(out.map((c) => `${c.kind}:${c.name}:${c.disk}`)).toEqual(['share:Photos:data1', 'folder:Games:data1']);
    expect(out[0]?.measuring).toBe(true);
  });
});
