/**
 * @file releaseText.test.ts
 * @description The words about a storage set from another system: counts, plurals and the size, and none of the words the UI never uses.
 */
import { describe, expect, it } from 'vitest';
import { releaseLine, releaseParts, releaseSentence } from './releaseText';

const synology = { arrays: ['md125', 'md127', 'md126'], groups: ['vg1'], groupBytes: 7.3e12 };

describe('releaseText', () => {
  it('counts arrays and groups and gives the size of the groups', () => {
    expect(releaseParts(synology)).toBe('3 RAID arrays, 1 LVM group with 7.3 TB');
    expect(releaseSentence(synology)).toBe('This disk was part of a storage set from another system (3 RAID arrays, 1 LVM group with 7.3 TB). Erasing removes them too.');
  });

  it('uses the singular and leaves out what is not there', () => {
    expect(releaseParts({ arrays: ['md0'], groups: [], groupBytes: 0 })).toBe('1 RAID array');
    expect(releaseParts({ arrays: [], groups: ['a', 'b'], groupBytes: 0 })).toBe('2 LVM groups');
  });

  it('never says mount, volume or bind', () => {
    for (const text of [releaseSentence(synology), releaseLine(synology)]) expect(text).not.toMatch(/mount|volume|bind/i);
  });
});
