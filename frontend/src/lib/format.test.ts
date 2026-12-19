/**
 * @file format.test.ts
 * @description Tests byte formatting against typical sizes.
 */
import { describe, expect, it } from 'vitest';
import { formatBytes } from './format';

describe('formatBytes', () => {
  it('formats sizes', () => {
    expect(formatBytes(8001563222016)).toBe('8 TB');
    expect(formatBytes(4.9e12)).toBe('4.9 TB');
    expect(formatBytes(640e9)).toBe('640 GB');
    expect(formatBytes(38e6)).toBe('38 MB');
    expect(formatBytes(512)).toBe('512 B');
  });

  it('never shows "10.0"', () => {
    expect(formatBytes(9.96e9)).toBe('10 GB');
  });

  it('handles nonsense', () => {
    expect(formatBytes(-1)).toBe('—');
    expect(formatBytes(Number.NaN)).toBe('—');
  });
});

describe('the other numbers', () => {
  it('formats rates in bits', async () => {
    const { formatRate, formatLinkSpeed, formatUptime, formatPercent } = await import('./format');
    expect(formatRate(5250000)).toBe('42 Mb/s');
    expect(formatRate(750000)).toBe('6 Mb/s');
    expect(formatLinkSpeed(1000)).toBe('1 Gb/s');
    expect(formatLinkSpeed(0)).toBe('');
    expect(formatUptime(2001600)).toBe('up 23 days');
    expect(formatPercent(11.4)).toBe('11.4%');
    expect(formatPercent(null)).toBe('—');
  });
});
