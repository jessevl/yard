/**
 * @file night.test.ts
 * @description The weather, the backup van and the crane's beat of the yard: one cloud per problem, rain that falls for 6 s then rests, a van that drives while a backup runs and is parked with reduced motion, and a hook that follows the 2.2 s beat only while the yard works and no container is being lifted.
 * Used by: the test run.
 */
import { Clay } from '@frameer/clay/clay';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as machines from '../../kit/machines';
import { REST_MS, beat } from '../../kit/motion';
import { fakeContext, testFrame, testPalette, type FakeContext } from '../../kit/test/fakeContext';
import * as things from '../../kit/things';
import { alert, app, backups } from '../fixtures';
import { CRANE } from '../layout';
import { yardModel, type YardInput } from '../model';
import { drawYard } from '../drawYard';
import { TRIP_MS, drawBackupVan } from './backupVan';
import { craneHook } from './beat';
import type { LayerArgs } from './types';
import { drawWeather } from './weather';

afterEach(() => vi.restoreAllMocks());

function args(input: Partial<YardInput>, o: { now?: number; start?: number; reduced?: boolean; hour?: number; dark?: boolean } = {}): LayerArgs & { c: FakeContext } {
  const c = fakeContext();
  const yp = testPalette(o.dark ?? false);
  const model = yardModel({ apps: [app('a'), app('b')], alerts: [], summary: null, backups: null, offline: false, hovered: null, ...input });
  const frame = testFrame({ now: o.now ?? 0, reduced: o.reduced, dark: o.dark });
  return { K: new Clay(c, 100, 100, 30, yp), c, yp, model, frame, hour: o.hour ?? 12, seen: () => o.start ?? 0 };
}

describe('drawWeather', () => {
  const failing = { apps: [app('a', { state: 'failed' }), app('b', { state: 'unhealthy' }), app('c')], alerts: [alert({ level: 'watch', link: '/host/updates' })] };

  it('hangs one cloud over each problem, up to three', () => {
    const cloud = vi.spyOn(things, 'cloud');
    drawWeather(args(failing));
    expect(cloud).toHaveBeenCalledTimes(3);
    cloud.mockClear();
    drawWeather(args({}));
    expect(cloud).not.toHaveBeenCalled();
  });

  it('makes the failed cloud darker than the one that needs a look', () => {
    const cloud = vi.spyOn(things, 'cloud');
    const a = args(failing);
    drawWeather(a);
    const tones = cloud.mock.calls.map((call) => call[6]);
    expect(tones).toContain(a.yp.g[4]);
    expect(tones).toContain(a.yp.g[2]);
  });

  it('lets the rain fall for 6 s from its first frame, then rests', () => {
    expect(drawWeather(args(failing, { now: 1000, start: 0 }))).toBe(true);
    expect(drawWeather(args(failing, { now: REST_MS + 1, start: 0 }))).toBe(false);
  });

  it('is still with reduced motion, and still draws the streaks of a failure', () => {
    const a = args(failing, { now: 1000, start: 0, reduced: true });
    expect(drawWeather(a)).toBe(false);
    expect(a.c.calls.stroke).toBeGreaterThanOrEqual(9);
  });

  it('does not rain for a warning alone', () => {
    expect(drawWeather(args({ apps: [app('a', { state: 'unhealthy' })] }))).toBe(false);
  });

  it('puts the office under its own cloud for a host problem', () => {
    const cloud = vi.spyOn(things, 'cloud');
    drawWeather(args({ alerts: [alert({ link: '/host/updates' })] }));
    expect(cloud).toHaveBeenCalledTimes(1);
  });
});

describe('drawBackupVan', () => {
  const running = { backups: backups('running') };

  it('drives while a backup runs and loops', () => {
    const van = vi.spyOn(machines, 'van');
    expect(drawBackupVan(args(running, { now: 2000, start: 0 }))).toBe(true);
    const x1 = van.mock.calls[0]?.[1] as number;
    expect(drawBackupVan(args(running, { now: 6000, start: 0 }))).toBe(true);
    const x2 = van.mock.calls[1]?.[1] as number;
    expect(x2).toBeGreaterThan(x1);
    expect(x1).toBeGreaterThanOrEqual(1.75);
    drawBackupVan(args(running, { now: TRIP_MS + 100, start: 0 }));
    expect(van.mock.calls[2]?.[1] as number).toBeLessThan(x1);
  });

  it('does not draw while no backup runs', () => {
    const van = vi.spyOn(machines, 'van');
    expect(drawBackupVan(args({ backups: backups('succeeded') }))).toBe(false);
    expect(van).not.toHaveBeenCalled();
  });

  it('is parked at the gate with reduced motion', () => {
    const van = vi.spyOn(machines, 'van');
    expect(drawBackupVan(args(running, { now: 5000, reduced: true }))).toBe(false);
    expect(van.mock.calls[0]?.[1]).toBe(1.75);
  });

  it('casts a warm glow ahead of it at night only', () => {
    const night = args(running, { now: 2000, hour: 3 });
    drawBackupVan(night);
    const day = args(running, { now: 2000, hour: 12 });
    drawBackupVan(day);
    expect(night.c.calls.createRadialGradient ?? 0).toBeGreaterThan(day.c.calls.createRadialGradient ?? 0);
  });

  it('moves the yard picture while the backup runs, and rests when it stops', () => {
    const yp = testPalette();
    const draw = (b: ReturnType<typeof backups>) => drawYard(fakeContext(), testFrame({ now: 1000 }), yardModel({ apps: [app('a')], alerts: [], summary: null, backups: b, offline: false, hovered: null }), { hour: 12, seen: () => 0, yp });
    expect(draw(backups('running'))).toBe(true);
    expect(draw(backups('succeeded'))).toBe(false);
  });
});

describe('craneHook', () => {
  it('follows the beat while the yard works and nothing is being lifted', () => {
    const now = 700;
    const hook = craneHook(args({ backups: backups('running') }, { now }));
    expect(hook).toEqual({ x: CRANE.restX, z: CRANE.restZ - 0.3 * beat(now) });
    const down = craneHook(args({ backups: backups('running') }, { now: 0 }));
    const up = craneHook(args({ backups: backups('running') }, { now: 1100 }));
    expect(up?.z).toBeLessThan(down?.z ?? 0);
  });

  it('leaves the hook to the lift when the crane has a container', () => {
    expect(craneHook(args({ apps: [app('a', { state: 'restarting' })], backups: backups('running') }))).toBeNull();
  });

  it('is null at rest and with reduced motion', () => {
    expect(craneHook(args({}))).toBeNull();
    expect(craneHook(args({ backups: backups('running') }, { reduced: true }))).toBeNull();
  });

  it('moves the picture while the hook is on the beat', () => {
    const model = { ...yardModel({ apps: [app('a')], alerts: [], summary: null, backups: null, offline: false, hovered: null }), working: true };
    expect(drawYard(fakeContext(), testFrame({ now: 500 }), model, { hour: 12, seen: () => 0, yp: testPalette() })).toBe(true);
  });
});
