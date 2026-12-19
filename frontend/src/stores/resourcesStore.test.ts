/**
 * @file resourcesStore.test.ts
 * @description The graphics card's series on the Resources page: asked for only when the server has a running card, before the per-core ones that may fall off the end, and appended live.
 */
import { describe, expect, it } from 'vitest';
import type { HostSample } from '@/api';
import { sampleValues, seriesFor } from './resourcesStore';

const sample = { cpu: 1, cores: Array.from({ length: 64 }, () => 1), temp: null, mem: {}, disks: [], interfaces: [], graphics: null } as unknown as HostSample;
const withCard: HostSample = { ...sample, graphics: { use: 0, memUsed: null, memTotal: null, temp: 45, power: 7.6, powerLimit: 70 } };

describe('the graphics card in Resources', () => {
  it('is asked for only with a card, also on a server with many cores', () => {
    expect(seriesFor(sample)).not.toContain('gpu_power');
    expect(seriesFor(withCard)).toContain('gpu_power');
    expect(seriesFor(withCard)).toHaveLength(40);
  });

  it('adds live values the card reports', () => {
    expect(sampleValues(withCard)).toMatchObject({ gpu_use: 0, gpu_power: 7.6, gpu_temp: 45 });
    expect(sampleValues(sample)).not.toHaveProperty('gpu_power');
  });
});
