/**
 * @file floodlights.test.ts
 * @description The floodlights: none by day, four in the evening and in dark mode, switching on one by one 250 ms apart with a 400 ms fade, and simply on with reduced motion.
 * Used by: the test run.
 */
import { Clay } from '@frameer/clay/clay';
import { describe, expect, it, vi } from 'vitest';
import * as lights from '../../kit/lights';
import { fakeContext, testFrame, testPalette } from '../../kit/test/fakeContext';
import { yardModel } from '../model';
import { LIGHT_FADE_MS, LIGHT_STEP_MS, drawFloodlights } from './floodlights';
import type { LayerArgs } from './types';

function args(hour: number, o: { dark?: boolean; now?: number; reduced?: boolean; start?: number } = {}): LayerArgs {
  const c = fakeContext();
  const yp = testPalette(o.dark ?? false);
  const model = yardModel({ apps: [], alerts: [], summary: null, backups: null, offline: false, hovered: null });
  const frame = testFrame({ dark: o.dark, now: o.now ?? 0, reduced: o.reduced });
  return { K: new Clay(c, 100, 100, 30, yp), c, yp, model, frame, hour, seen: () => o.start ?? 0 };
}

/** The strengths each of the four lights was drawn at. */
function strengths(a: LayerArgs): number[] {
  const spy = vi.spyOn(lights, 'floodlight');
  const moving = drawFloodlights(a);
  const on = spy.mock.calls.map((call) => call[4]);
  spy.mockRestore();
  return [moving ? 1 : 0, ...on];
}

describe('drawFloodlights', () => {
  it('lights nothing by day in light mode', () => {
    const spy = vi.spyOn(lights, 'floodlight');
    expect(drawFloodlights(args(12))).toBe(false);
    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });

  it('lights four poles in the evening, at night and in dark mode by day', () => {
    for (const a of [args(19), args(2), args(12, { dark: true })]) {
      const spy = vi.spyOn(lights, 'floodlight');
      drawFloodlights(a);
      expect(spy).toHaveBeenCalledTimes(4);
      spy.mockRestore();
    }
  });

  it('switches them on one by one, 250 ms apart, each fading over 400 ms', () => {
    const [moving, ...on] = strengths(args(19, { now: 1100, start: 1000 }));
    expect(moving).toBe(1);
    expect(on[0]).toBeCloseTo(0.25);
    expect(on[1]).toBe(0);
    expect(on[2]).toBe(0);
    expect(on[3]).toBe(0);
    const [, ...later] = strengths(args(19, { now: 1000 + LIGHT_STEP_MS * 2 + 200, start: 1000 }));
    expect(later[0]).toBe(1);
    expect(later[1]).toBe(1);
    expect(later[2]).toBeCloseTo(0.5);
    expect(later[3]).toBe(0);
  });

  it('stops moving once the last light is fully on', () => {
    const done = 1000 + LIGHT_STEP_MS * 3 + LIGHT_FADE_MS;
    expect(strengths(args(19, { now: done - 1, start: 1000 }))[0]).toBe(1);
    expect(strengths(args(19, { now: done, start: 1000 }))).toEqual([0, 1, 1, 1, 1]);
  });

  it('starts a separate switch-on for dark mode and for the evening', () => {
    const keys: string[] = [];
    const a = { ...args(19, { dark: true }), seen: (k: string) => (keys.push(k), 0) };
    drawFloodlights(a);
    expect(keys).toEqual(['lights:dark']);
    keys.length = 0;
    drawFloodlights({ ...args(19), seen: (k: string) => (keys.push(k), 0) });
    expect(keys).toEqual(['lights:late']);
  });

  it('is simply on with reduced motion', () => {
    expect(strengths(args(19, { now: 1000, start: 1000, reduced: true }))).toEqual([0, 1, 1, 1, 1]);
  });
});
