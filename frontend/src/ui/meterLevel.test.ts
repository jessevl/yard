/**
 * @file meterLevel.test.ts
 * @description The meter is coral under 80%, orange from 80 to 90% and red over 90%.
 */
import { describe, expect, it } from 'vitest';
import { clampPercent, meterLevel, METER_FILL } from './meterLevel';

describe('meterLevel', () => {
  it('switches at 80 and above 90', () => {
    expect(meterLevel(0)).toBe('normal');
    expect(meterLevel(79.9)).toBe('normal');
    expect(meterLevel(80)).toBe('watch');
    expect(meterLevel(90)).toBe('watch');
    expect(meterLevel(90.1)).toBe('critical');
    expect(meterLevel(100)).toBe('critical');
  });

  it('fills coral, then orange, then red', () => {
    expect(METER_FILL.normal).toBe('var(--coral)');
    expect(METER_FILL.watch).toBe('var(--hue-orange-stroke)');
    expect(METER_FILL.critical).toBe('var(--hue-red-stroke)');
  });

  it('clamps what it draws', () => {
    expect(clampPercent(-5)).toBe(0);
    expect(clampPercent(140)).toBe(100);
    expect(clampPercent(Number.NaN)).toBe(0);
  });
});
