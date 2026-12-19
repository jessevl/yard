/**
 * @file power.test.ts
 * @description Tests of the power layer and the trees: the dark wash and its strength on light and dark paper, which lamps are lit when the box is on, dark or waking, the glow that fades in over 600 ms when an app runs again (none with reduced motion), and the tree count from 0 to 5 standing inside the picture.
 * Used by: the test run.
 */
import { Clay } from '@frameer/clay/clay';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as shapes from '@frameer/clay/shapes';
import { fakeContext, testFrame, testPalette } from '../../kit/test/fakeContext';
import { YD } from '../layout';
import { app, summary } from '../fixtures';
import { yardModel, type YardModel } from '../model';
import { drawPower, GLOW_MS, lampLit } from './power';
import { drawTrees, treeY } from './trees';
import type { LayerArgs } from './types';

const base = (apps = [app('a'), app('b', { state: 'restarting' })], o: Partial<YardModel> = {}): YardModel => ({
  ...yardModel({ apps, alerts: [], summary: summary(), backups: null, offline: false, hovered: null }),
  ...o,
});

function args(model: YardModel, o: { dark?: boolean; now?: number; reduced?: boolean; seen?: number } = {}): LayerArgs & { c: ReturnType<typeof fakeContext> } {
  const c = fakeContext();
  const yp = testPalette(o.dark);
  const frame = testFrame({ dark: o.dark, now: o.now ?? 0, reduced: o.reduced });
  return { K: new Clay(c, 100, 100, 30, yp), c, yp, model, frame, hour: 12, seen: () => o.seen ?? 0 };
}

afterEach(() => vi.restoreAllMocks());

describe('lampLit', () => {
  it('is on for every bay and the office when the power is on', () => {
    const a = args(base());
    expect(lampLit(a, 'a')).toBe(true);
    expect(lampLit(a, 'office')).toBe(true);
  });

  it('is off for every bay and the office in a power cut', () => {
    const a = args(base(undefined, { power: 'dark' }));
    expect(lampLit(a, 'a')).toBe(false);
    expect(lampLit(a, 'b')).toBe(false);
    expect(lampLit(a, 'office')).toBe(false);
  });

  it('keeps the lights of apps that are not running off while the box wakes, and the office on', () => {
    const a = args(base(undefined, { power: 'waking' }));
    expect(lampLit(a, 'a')).toBe(true);
    expect(lampLit(a, 'b')).toBe(false);
    expect(lampLit(a, 'office')).toBe(true);
  });
});

describe('drawPower', () => {
  it('lays a dark wash over the yard in a power cut: stronger on light paper than on dark', () => {
    const light = args(base(undefined, { power: 'dark' }));
    expect(drawPower(light)).toBe(false);
    expect(light.c.fillStyle).toMatch(/,0\.55\)$/);
    expect(light.c.calls.fillRect).toBe(1);
    const dark = args(base(undefined, { power: 'dark' }), { dark: true });
    drawPower(dark);
    expect(dark.c.fillStyle).toMatch(/,0\.35\)$/);
  });

  it('draws nothing when the power is on', () => {
    const a = args(base());
    expect(drawPower(a)).toBe(false);
    expect(a.c.calls.fillRect ?? 0).toBe(0);
    expect(a.c.calls.createRadialGradient ?? 0).toBe(0);
  });

  it('fades the glow of an app that runs in over 600 ms, then is still', () => {
    const model = base([app('a'), app('b', { state: 'restarting' })], { power: 'waking' });
    const glow = vi.spyOn(Clay.prototype, 'glow');
    expect(drawPower(args(model, { now: 100, seen: 0 }))).toBe(true);
    const fading = glow.mock.calls.length;
    expect(fading).toBe(1);
    expect(drawPower(args(model, { now: GLOW_MS + 1, seen: 0 }))).toBe(false);
    expect(glow.mock.calls.length).toBe(fading);
  });

  it('has no fade with reduced motion', () => {
    const model = base([app('a')], { power: 'waking' });
    expect(drawPower(args(model, { now: 100, seen: 0, reduced: true }))).toBe(false);
  });

  it('does not light a bay that is not running', () => {
    const glow = vi.spyOn(Clay.prototype, 'glow');
    drawPower(args(base([app('b', { state: 'restarting' })], { power: 'waking' }), { now: 100 }));
    expect(glow).not.toHaveBeenCalled();
  });
});

describe('drawTrees', () => {
  it.each([0, 1, 3, 5])('draws %i trees', (n) => {
    const cone = vi.spyOn(shapes, 'cone');
    drawTrees(args(base(undefined, { trees: n })));
    expect(cone).toHaveBeenCalledTimes(n);
  });

  it('never draws more than five', () => {
    const cone = vi.spyOn(shapes, 'cone');
    drawTrees(args(base(undefined, { trees: 9 })));
    expect(cone).toHaveBeenCalledTimes(5);
  });

  it('stands them outside the left edge, evenly spaced, short of the front corner', () => {
    for (const n of [1, 3, 5]) {
      const ys = Array.from({ length: n }, (_, i) => treeY(i, n));
      expect(Math.min(...ys)).toBeGreaterThan(0.3);
      expect(Math.max(...ys)).toBeLessThan(YD - 1);
      const gaps = ys.slice(1).map((y, i) => y - (ys[i] ?? 0));
      for (const g of gaps) expect(g).toBeCloseTo(gaps[0] ?? 0, 6);
    }
  });
});
