/**
 * @file drawYard.test.ts
 * @description Tests of the yard's drawing: it draws in light and dark at desktop and phone sizes, plays the crane's lift for at most a minute, lifts a hovered row, stays still with reduced motion, counts its containers and draws nothing but the slab while loading.
 * Used by: the test run.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as containerModule from '../kit/container';
import * as floodlightsModule from './layers/floodlights';
import { fakeContext, testFrame, testPalette } from '../kit/test/fakeContext';
import { LIFT_MAX_MS } from '../kit/motion';
import { alert, app } from './fixtures';
import { drawYard } from './drawYard';
import { yardModel, type YardInput, type YardModel } from './model';

const model = (apps: ReturnType<typeof app>[] | null, o: Partial<YardInput> = {}): YardModel =>
  yardModel({ apps, alerts: [], summary: null, backups: null, offline: false, hovered: null, ...o });

const SIZES: Array<[number, number]> = [
  [1200, 280],
  [375, 220],
];

afterEach(() => vi.restoreAllMocks());

describe.each([false, true])('drawYard (dark: %s)', (dark) => {
  it.each(SIZES)('draws at %i x %i without throwing', (w, h) => {
    const m = model([app('a', { containers: 4 }), app('b', { updateAvailable: true }), app('p', { state: 'restarting' })], { alerts: [alert({ link: '/apps/a' })] });
    const c = fakeContext();
    expect(() => drawYard(c, testFrame({ dark, w, h }), m, { hour: 22, yp: testPalette(dark) })).not.toThrow();
    expect(c.calls.fill).toBeGreaterThan(0);
  });
});

describe('drawYard motion', () => {
  const restarting = model([app('paperless', { state: 'restarting', containers: 2 }), app('a')]);
  const yp = testPalette();
  const start = 1000;
  const seen = () => start;

  it('moves while the crane lifts a restarting app, then holds still after a minute', () => {
    expect(drawYard(fakeContext(), testFrame({ now: start + 1000, t: 1000 }), restarting, { hour: 12, seen, yp })).toBe(true);
    expect(drawYard(fakeContext(), testFrame({ now: start + LIFT_MAX_MS + 1000, t: LIFT_MAX_MS }), restarting, { hour: 12, seen, yp })).toBe(false);
  });

  it('shows the finished state with reduced motion', () => {
    expect(drawYard(fakeContext(), testFrame({ now: start + 1000, reduced: true }), restarting, { hour: 12, seen, yp })).toBe(false);
  });

  it('is still with no crane, no hover and no moving layer', () => {
    expect(drawYard(fakeContext(), testFrame({ now: 5000 }), model([app('a'), app('b')]), { hour: 12, seen, yp })).toBe(false);
  });

  it('lifts a hovered row for 200 ms, then is still', () => {
    const m = model([app('a'), app('b')], { hovered: 'a' });
    expect(drawYard(fakeContext(), testFrame({ now: start + 100 }), m, { hour: 12, seen, yp })).toBe(true);
    expect(drawYard(fakeContext(), testFrame({ now: start + 300 }), m, { hour: 12, seen, yp })).toBe(false);
    expect(drawYard(fakeContext(), testFrame({ now: start + 100, reduced: true }), m, { hour: 12, seen, yp })).toBe(false);
  });
});

describe('drawYard contents', () => {
  it('draws one container per container of each bay, plus the crates', () => {
    const spy = vi.spyOn(containerModule, 'container');
    const m = model([app('a', { containers: 4, updateAvailable: true }), app('b', { containers: 2 }), app('c', { containers: 1, updateAvailable: true })]);
    drawYard(fakeContext(), testFrame(), m, { hour: 12, yp: testPalette() });
    expect(spy).toHaveBeenCalledTimes(4 + 2 + 1 + 2);
  });

  it('draws no container and no van while loading', () => {
    const spy = vi.spyOn(containerModule, 'container');
    const c = fakeContext();
    expect(drawYard(c, testFrame(), model(null), { hour: 12, yp: testPalette() })).toBe(false);
    expect(spy).not.toHaveBeenCalled();
    expect(c.calls.fill).toBeGreaterThan(0);
  });

  it('tints the picture at night and not by day', () => {
    const day = fakeContext();
    const night = fakeContext();
    const m = model([app('a')]);
    drawYard(day, testFrame(), m, { hour: 12, yp: testPalette() });
    drawYard(night, testFrame(), m, { hour: 23, yp: testPalette() });
    expect(night.calls.fillRect ?? 0).toBeGreaterThan(day.calls.fillRect ?? 0);
  });
});

describe('drawYard in a power cut', () => {
  it('leaves the floodlights off while the box is dark, and draws them when it is on', () => {
    const spy = vi.spyOn(floodlightsModule, 'drawFloodlights');
    const yp = testPalette(true);
    drawYard(fakeContext(), testFrame({ dark: true }), { ...model([app('a')]), power: 'dark' }, { hour: 22, yp });
    expect(spy).not.toHaveBeenCalled();
    drawYard(fakeContext(), testFrame({ dark: true }), model([app('a')]), { hour: 22, yp });
    expect(spy).toHaveBeenCalledTimes(1);
  });
});
