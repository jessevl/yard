/**
 * @file meterLevel.ts
 * @description The meter's thresholds: coral while normal (under 80%), orange from 80 to 90%, red over 90%, the same levels as the disk alert rule's defaults.
 * Used by: Meter.
 */

export type MeterLevel = 'normal' | 'watch' | 'critical';

export const WATCH_PERCENT = 80;
export const CRITICAL_PERCENT = 90;

export function meterLevel(percent: number): MeterLevel {
  if (percent > CRITICAL_PERCENT) return 'critical';
  if (percent >= WATCH_PERCENT) return 'watch';
  return 'normal';
}

/** The fill of each level: coral is the normal meter, as Drift's storage meter is. */
export const METER_FILL: Record<MeterLevel, string> = {
  normal: 'var(--coral)',
  watch: 'var(--hue-orange-stroke)',
  critical: 'var(--hue-red-stroke)',
};

/** Clamps a share to 0–100 for drawing. */
export function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(100, Math.max(0, value));
}
