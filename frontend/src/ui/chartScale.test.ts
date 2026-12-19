/**
 * @file chartScale.test.ts
 * @description Sparkline scaling: time across the width, values between the floor and the ceiling inside the padding, gaps break the line, and hover finds the nearest point.
 */
import { describe, expect, it } from 'vitest';
import type { Point } from '@/api';
import { fitScale, niceMax, nearestIndex, segmentsOf, xOf, yOf } from './chartScale';

const points: Point[] = [
  [100, 10],
  [110, 30],
  [120, 20],
];

describe('chart scaling', () => {
  it('fits non-negative data from 0 to its maximum', () => {
    const scale = fitScale(points, { width: 200, height: 36 });
    expect(scale).toMatchObject({ from: 100, to: 120, min: 0, max: 30 });
    expect(xOf(scale, 100)).toBe(0);
    expect(xOf(scale, 120)).toBe(200);
    expect(yOf(scale, 30)).toBe(1);
    expect(yOf(scale, 0)).toBe(35);
  });

  it('honours fixed bounds and a window, and clamps outliers', () => {
    const scale = fitScale(points, { width: 100, height: 100, min: 0, max: 100, from: 0, to: 200, pad: 0 });
    expect(xOf(scale, 100)).toBe(50);
    expect(yOf(scale, 50)).toBe(50);
    expect(yOf(scale, 500)).toBe(0);
  });

  it('draws a flat line mid-height', () => {
    const flat: Point[] = [
      [0, 5],
      [10, 5],
    ];
    const scale = fitScale(flat, { width: 10, height: 10, pad: 0 });
    expect(yOf(scale, 5)).toBeGreaterThan(0);
    expect(yOf(scale, 5)).toBeLessThan(10);
  });

  it('turns points into polyline runs and breaks at gaps', () => {
    const scale = fitScale(points, { width: 200, height: 36 });
    expect(segmentsOf(points, scale)).toEqual(['0,23.67 100,1 200,12.33']);
    const gappy: Point[] = [
      [0, 1],
      [10, 1],
      [200, 1],
      [210, 1],
    ];
    expect(segmentsOf(gappy, fitScale(gappy, { width: 210, height: 10 }), 10)).toHaveLength(2);
    expect(segmentsOf([], scale)).toEqual([]);
  });

  it('finds the nearest point under the pointer', () => {
    const scale = fitScale(points, { width: 200, height: 36 });
    expect(nearestIndex(points, scale, 0)).toBe(0);
    expect(nearestIndex(points, scale, 110)).toBe(1);
    expect(nearestIndex(points, scale, 199)).toBe(2);
    expect(nearestIndex([], scale, 10)).toBe(-1);
  });
});

describe('niceMax', () => {
  it('rounds up to a round number and keeps a minimum span', () => {
    expect(niceMax(0.1, 2)).toBe(2);
    expect(niceMax(11.7)).toBe(20);
    expect(niceMax(3.1)).toBe(4);
    expect(niceMax(0)).toBe(1);
    expect(niceMax(0, 2)).toBe(2);
  });
});
