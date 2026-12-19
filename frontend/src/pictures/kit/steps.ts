/**
 * @file steps.ts
 * @description The quantiser: numbers a picture shows are rounded to a few steps (with a quarter-step hysteresis) so a new metrics sample repaints nothing unless a step changed. Fill levels in eighths, disk warmth in four steps, network traffic in five, trees by uptime, counts capped.
 * Used by: the disk, backup, network and yard pictures through their models.
 */

/**
 * The nearest of the evenly spaced levels k / steps (k = 0..steps) to `value`, clamped to 0..1, so `steps` 8 gives eighths.
 * With `prev` (a level this function returned), the result stays at `prev` until `value` is a quarter step past the boundary
 * to the next level.
 */
export function quantise(value: number, steps: number, prev?: number): number {
  const v = Math.max(0, Math.min(1, Number.isFinite(value) ? value : 0));
  if (prev !== undefined) {
    const held = Math.max(0, Math.min(steps, Math.round(prev * steps))) / steps;
    // A boundary is half a step from the held level; the hysteresis adds a quarter step.
    if (Math.abs(v - held) < 0.75 / steps) return held;
  }
  return Math.round(v * steps) / steps;
}

/** A fill fraction in eighths. */
export function fillStep(fraction: number, prev?: number): number {
  return quantise(fraction, 8, prev);
}

/** Disk warmth: 0 up to 35 C, 1 to 42, 2 to 50, 3 above; unknown is 0. */
export function warmthStep(tempC: number | null): 0 | 1 | 2 | 3 {
  if (tempC === null || !Number.isFinite(tempC) || tempC <= 35) return 0;
  if (tempC <= 42) return 1;
  if (tempC <= 50) return 2;
  return 3;
}

/** Network traffic in five steps: 0, under 1 Mb/s, under 10, under 50, 50 and up (bytes per second). */
export function trafficStep(bytesPerSecond: number): 0 | 1 | 2 | 3 | 4 {
  if (!(bytesPerSecond > 0)) return 0;
  if (bytesPerSecond < 125_000) return 1;
  if (bytesPerSecond < 1_250_000) return 2;
  if (bytesPerSecond < 6_250_000) return 3;
  return 4;
}

const THIRTY_DAYS = 2_592_000;

/** One tree per full 30 days of host uptime since boot, at most five. */
export function treesFor(uptimeSeconds: number): number {
  return Math.max(0, Math.min(5, Math.floor(uptimeSeconds / THIRTY_DAYS)));
}

/** A count held to its cap (containers 4 per bay, bays 6, crates 5, slabs 12, jars 8). */
export function capped(n: number, max: number): number {
  return Math.max(0, Math.min(max, Math.floor(n)));
}
