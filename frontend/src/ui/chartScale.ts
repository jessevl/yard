/**
 * @file chartScale.ts
 * @description The geometry of sparklines and charts, kept pure so it is tested on its own: time maps to x over the chart's window and value to y between a floor and a ceiling. Points more than six steps apart are a gap (Yard was down or the series is missing), so the line breaks there instead of drawing a straight bridge; closer ones are joined, as the collector may skip a beat and older history can be coarser than the range's step.
 * Used by: Sparkline and LineChart.
 */
import type { Point } from '@/api';

export interface Scale {
  /** The time window, unix seconds. */
  from: number;
  to: number;
  min: number;
  max: number;
  width: number;
  height: number;
  /** Space kept free at the top and bottom, so a 2 px line is not cut. */
  pad: number;
}

export interface ScaleOptions {
  width: number;
  height: number;
  /** Fixed bounds; by default the data's own range (with 0 as the floor for non-negative data). */
  min?: number;
  max?: number;
  from?: number;
  to?: number;
  pad?: number;
}

/** The scale that fits these points. A flat series sits mid-height. */
export function fitScale(points: readonly Point[], options: ScaleOptions): Scale {
  const values = points.map((point) => point[1]).filter(Number.isFinite);
  const dataMin = values.length ? Math.min(...values) : 0;
  const dataMax = values.length ? Math.max(...values) : 1;
  let min = options.min ?? (dataMin >= 0 ? 0 : dataMin);
  let max = options.max ?? dataMax;
  // A flat series (or one value) sits mid-height rather than on an edge.
  if (dataMin === dataMax && values.length && options.min === undefined && options.max === undefined) {
    min = dataMin - 1;
    max = dataMax + 1;
  }
  if (max <= min) max = min + 1;
  const first = points[0]?.[0] ?? 0;
  const last = points[points.length - 1]?.[0] ?? first + 1;
  const from = options.from ?? first;
  const to = Math.max(options.to ?? last, from + 1);
  return { from, to, min, max, width: options.width, height: options.height, pad: options.pad ?? 1 };
}

export function xOf(scale: Scale, time: number): number {
  return ((time - scale.from) / (scale.to - scale.from)) * scale.width;
}

export function yOf(scale: Scale, value: number): number {
  const share = (Math.min(scale.max, Math.max(scale.min, value)) - scale.min) / (scale.max - scale.min);
  return scale.height - scale.pad - share * (scale.height - 2 * scale.pad);
}

const NICE = [1, 2, 4, 6, 8, 10];

/** The next round number at or above `value` (1, 2, 4, 6, 8 times a power of ten), so the axis ticks read 0, 1, 2 instead of 0, 0.87, 1.74; never below `minSpan`. */
export function niceMax(value: number, minSpan = 0): number {
  const v = Math.max(value, minSpan);
  if (!Number.isFinite(v) || v <= 0) return minSpan > 0 ? minSpan : 1;
  const power = 10 ** Math.floor(Math.log10(v));
  const mantissa = v / power;
  return (NICE.find((n) => n >= mantissa - 1e-9) ?? 10) * power;
}

/** How many steps apart two points may be and still be joined. */
export const GAP_STEPS = 6;

const round = (n: number) => Math.round(n * 100) / 100;

/** The polyline `points` attributes, one per unbroken run of points. `step` is the expected seconds between points. */
export function segmentsOf(points: readonly Point[], scale: Scale, step?: number): string[] {
  const segments: string[] = [];
  let current: string[] = [];
  let previous: number | null = null;
  const limit = step ? step * GAP_STEPS : Number.POSITIVE_INFINITY;
  for (const [time, value] of points) {
    if (!Number.isFinite(value)) continue;
    if (previous !== null && time - previous > limit) {
      if (current.length) segments.push(current.join(' '));
      current = [];
    }
    current.push(`${round(xOf(scale, time))},${round(yOf(scale, value))}`);
    previous = time;
  }
  if (current.length) segments.push(current.join(' '));
  return segments;
}

/** The index of the point nearest to an x position, for the hover readout; -1 without points. */
export function nearestIndex(points: readonly Point[], scale: Scale, x: number): number {
  if (points.length === 0) return -1;
  const time = scale.from + (x / scale.width) * (scale.to - scale.from);
  let best = 0;
  let distance = Number.POSITIVE_INFINITY;
  points.forEach(([t], index) => {
    const d = Math.abs(t - time);
    if (d < distance) {
      distance = d;
      best = index;
    }
  });
  return best;
}
