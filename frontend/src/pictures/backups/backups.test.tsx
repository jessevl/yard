/**
 * @file backups.test.tsx
 * @description The backup pictures: the three places' lights at the freshness boundaries (36 hours, 7 days, failed, none, not attached), the trip's state, the layers' model; the drawings (light and dark, 375 px, the van's lap and its stop with hazards that rest, the layers' settle, reduced motion, counts of what is drawn); the boxes.
 * Used by: the test run.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, BackupsOverview, Destination, RunView } from '@/api';
import * as machines from '@/pictures/kit/machines';
import { REST_MS } from '@/pictures/kit/motion';
import * as pieces from '@/pictures/kit/pieces';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import * as things from '@/pictures/kit/things';
import { drawLayers, SETTLE_MS } from './drawLayers';
import { drawPlaces } from './drawPlaces';
import { drawTrip, FAIL_TRAVEL_MS, LAP_MS, PAUSE_MS, vanX } from './drawTrip';
import { LayersPicture, PlacesStrip, TripStrip } from './index';
import { layersModel, placesModel, tripState } from './model';

const NOW = Date.parse('2026-11-01T12:00:00Z');
const ago = (ms: number) => new Date(NOW - ms).toISOString();
const H = 3_600_000;

function run(over: Partial<RunView> = {}): RunView {
  return { id: 'r', job: 'b1', destination: 'd1', status: 'succeeded', trigger: 'schedule', startedAt: ago(H), finishedAt: ago(H), changedBytes: 0, totalBytes: 0, duration: 1, restorePoints: 5, snapshots: [], error: '', jobId: 'j', ...over };
}
function dest(id: string, kind: Destination['kind'], available = true): Destination {
  return { id, name: id, kind, config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: null, available, reason: '', jobs: 1, gone: false, address: '' };
}
function job(parts: Array<{ destination: string; last?: RunView | null; lastSuccess?: RunView | null }>, over: Partial<BackupJob['status']> = {}): BackupJob {
  return {
    id: 'b1', name: 'Photos', enabled: true, system: false, sources: { apps: [], folders: [], settings: false }, destinations: parts.map((p) => p.destination),
    schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
    status: { running: false, nextRun: '', status: 'succeeded', destinations: parts.map((p) => ({ destination: p.destination, name: p.destination, last: p.last ?? null, lastSuccess: p.lastSuccess ?? null, waiting: false })), ...over },
  };
}
function overview(destinations: Destination[], jobs: BackupJob[]): BackupsOverview {
  return { destinations, jobs, uncovered: 0, recoveryKey: { confirmedAt: null, cloudDestinations: 0, warning: '' }, pendingRestore: false };
}
const good = (ms: number) => run({ finishedAt: ago(ms), startedAt: ago(ms) });
const offsiteAge = (ms: number) => placesModel(overview([dest('d1', 's3')], [job([{ destination: 'd1', last: good(ms), lastSuccess: good(ms) }])]), NOW)[2];

afterEach(() => vi.restoreAllMocks());

describe('placesModel', () => {
  it('has the box, a disk here and off-site, in that order', () => {
    expect(placesModel(overview([], []), NOW).map((p) => p.key)).toEqual(['box', 'disk', 'offsite']);
  });
  it('the box is green while apps run and idle otherwise', () => {
    expect(placesModel(overview([], []), NOW)[0]).toMatchObject({ lamp: 'ok', words: 'Live data' });
    expect(placesModel(overview([], []), NOW, false)[0]).toMatchObject({ lamp: 'off', words: 'No apps running' });
  });
  it('a place with nothing set up is dashed with no light', () => {
    expect(placesModel(overview([], []), NOW).slice(1)).toEqual([
      { key: 'disk', title: 'A disk here', lamp: null, present: false, words: 'None yet' },
      { key: 'offsite', title: 'Off-site', lamp: null, present: false, words: 'None yet' },
    ]);
  });
  it('freshness: green up to 36 hours, orange up to 7 days, red beyond', () => {
    expect(offsiteAge(36 * H).lamp).toBe('ok');
    expect(offsiteAge(36 * H + 1000).lamp).toBe('warn');
    expect(offsiteAge(7 * 24 * H).lamp).toBe('warn');
    expect(offsiteAge(7 * 24 * H + 1000).lamp).toBe('bad');
    expect(offsiteAge(H).words).toMatch(/^Copy from /);
  });
  it('a failed latest run is red even when the last good copy is recent', () => {
    const p = placesModel(overview([dest('d1', 'sftp')], [job([{ destination: 'd1', last: run({ status: 'failed', startedAt: ago(H / 2) }), lastSuccess: good(5 * H) }])]), NOW)[2];
    expect(p.lamp).toBe('bad');
    expect(p.words).toMatch(/^Failed last run/);
  });
  it('configured but never copied: orange, or red after a failure', () => {
    expect(placesModel(overview([dest('d1', 's3')], [job([{ destination: 'd1' }])]), NOW)[2]).toMatchObject({ lamp: 'warn', words: 'No copy yet' });
    expect(placesModel(overview([dest('d1', 's3')], [job([{ destination: 'd1', last: run({ status: 'failed' }) }])]), NOW)[2].lamp).toBe('bad');
  });
  it('a disk here counts local and usb destinations; off-site counts s3 and sftp; the newest good copy over all jobs wins', () => {
    const o = overview([dest('u', 'usb'), dest('l', 'local'), dest('c', 's3')], [job([{ destination: 'u', lastSuccess: good(100 * H) }, { destination: 'l', lastSuccess: good(2 * H) }, { destination: 'c', lastSuccess: good(50 * H) }])]);
    const [, disk, off] = placesModel(o, NOW);
    expect(disk).toMatchObject({ lamp: 'ok', present: true });
    expect(off.lamp).toBe('warn');
  });
  it('a disk that is not attached is dashed and at best orange', () => {
    const p = placesModel(overview([dest('u', 'usb', false)], [job([{ destination: 'u', lastSuccess: good(H) }])]), NOW)[1];
    expect(p).toMatchObject({ lamp: 'warn', present: false });
    expect(p.words).toMatch(/^Not attached · copy from /);
  });
});

describe('tripState and layersModel', () => {
  it('a run going wins, then a failure, else idle', () => {
    expect(tripState(overview([], [job([], { running: true })]))).toBe('running');
    expect(tripState(overview([], [job([], { status: 'running' })]))).toBe('running');
    expect(tripState(overview([], [job([], { status: 'failed' }), job([], { running: true })]))).toBe('running');
    expect(tripState(overview([], [job([], { status: 'failed' })]))).toBe('failed');
    expect(tripState(overview([], [job([], { status: 'succeeded' })]))).toBe('idle');
  });
  it('layers: the points up to twelve, one place taken by a failed last night', () => {
    const pts = (n: number, over: Partial<BackupJob['status']> = {}) => job([{ destination: 'd', last: run({ restorePoints: n }) }], over);
    expect(layersModel(pts(5))).toEqual({ points: 5, failedLast: false });
    expect(layersModel(pts(41))).toEqual({ points: 12, failedLast: false });
    expect(layersModel(pts(41, { status: 'failed' }))).toEqual({ points: 11, failedLast: true });
    expect(layersModel(pts(5, { status: 'failed' }), true).failedLast).toBe(false);
    expect(layersModel(pts(0))).toEqual({ points: 0, failedLast: false });
  });
});

describe.each([false, true])('drawPlaces (dark: %s)', (dark) => {
  const o = overview([dest('u', 'usb'), dest('c', 's3')], [job([{ destination: 'u', lastSuccess: good(H) }, { destination: 'c', lastSuccess: good(H) }])]);
  it.each([[1200, 170], [375, 140], [300, 64]])('draws all three in %i by %i, still', (w, h) => {
    const server = vi.spyOn(machines, 'server');
    const lamp = vi.spyOn(pieces, 'lamp');
    const cloud = vi.spyOn(things, 'cloud');
    expect(drawPlaces(fakeContext(), testFrame({ dark, w, h }), placesModel(o, NOW))).toBe(false);
    expect(server).toHaveBeenCalledTimes(1);
    expect(cloud).toHaveBeenCalledTimes(1);
    expect(lamp.mock.calls.map((c) => c[4])).toEqual(['ok', 'ok', 'ok']); // the box's own light, the disk's and the depot's
  });
  it('draws dashed outlines and only the box light for places that are not set up', () => {
    const ghost = vi.spyOn(pieces, 'ghost');
    const lamp = vi.spyOn(pieces, 'lamp');
    drawPlaces(fakeContext(), testFrame({ dark }), placesModel(overview([], []), NOW));
    expect(ghost).toHaveBeenCalledTimes(2);
    expect(lamp).toHaveBeenCalledTimes(1);
  });
  it('stays still with reduced motion', () => {
    expect(drawPlaces(fakeContext(), testFrame({ dark, reduced: true }), placesModel(o, NOW))).toBe(false);
  });
});

describe.each([false, true])('drawTrip (dark: %s)', (dark) => {
  it('a run loops: the van moves, at any time, and rests with reduced motion', () => {
    expect(drawTrip(fakeContext(), testFrame({ dark, now: 5000 }), { failed: false, disk: true }, 0)).toBe(true);
    expect(drawTrip(fakeContext(), testFrame({ dark, now: 5 * (LAP_MS + PAUSE_MS) + 700 }), { failed: false, disk: true }, 0)).toBe(true);
    expect(drawTrip(fakeContext(), testFrame({ dark, now: 5000, reduced: true }), { failed: false, disk: true }, 0)).toBe(false);
  });
  it('a failure drives out and stops with bright hazards, then rests with a steady glow', () => {
    const van = vi.spyOn(machines, 'van');
    const m = { failed: true, disk: false };
    expect(drawTrip(fakeContext(), testFrame({ dark, now: 1000 }), m, 0)).toBe(true);
    expect(drawTrip(fakeContext(), testFrame({ dark, now: FAIL_TRAVEL_MS + REST_MS - 100 }), m, 0)).toBe(true);
    expect(drawTrip(fakeContext(), testFrame({ dark, now: FAIL_TRAVEL_MS + REST_MS + 100 }), m, 0)).toBe(false);
    expect(drawTrip(fakeContext(), testFrame({ dark, now: 1000, reduced: true }), m, 0)).toBe(false);
    expect(van.mock.calls.map((c) => c[5]?.hazard)).toEqual([1, 1, 0.5, 0.5]);
  });
  it('draws at 375 px', () => {
    expect(() => drawTrip(fakeContext(), testFrame({ dark, w: 375, h: 120 }), { failed: false, disk: false }, null)).not.toThrow();
  });
});

describe('vanX', () => {
  it('stops at 3.4 plus its length after a failure and ends at the depot after a run', () => {
    const stop = vanX({ failed: true, disk: true }, 60_000, false).x;
    expect(stop).toBeCloseTo(-0.2 + 3.6, 5);
    expect(vanX({ failed: false, disk: true }, 0, true).x).toBeGreaterThan(4);
    expect(vanX({ failed: false, disk: true }, 0, false).x).toBeCloseTo(-0.2, 5);
  });
});

describe.each([false, true])('drawLayers (dark: %s)', (dark) => {
  it('draws one slab per point; a dashed gap instead of a slab for a failed night', () => {
    const many = fakeContext();
    drawLayers(many, testFrame({ dark, w: 200, h: 150 }), { points: 12, failedLast: false }, null);
    const few = fakeContext();
    drawLayers(few, testFrame({ dark, w: 200, h: 150 }), { points: 3, failedLast: false }, null);
    expect(many.calls.fill ?? 0).toBeGreaterThan(few.calls.fill ?? 0);
    const gap = fakeContext();
    drawLayers(gap, testFrame({ dark }), { points: 3, failedLast: true }, null);
    expect(gap.calls.setLineDash).toBeGreaterThan(0);
    expect(few.calls.setLineDash ?? 0).toBe(0);
  });
  it('the newest slab settles for under a second after a new point, then is still; reduced motion shows it settled', () => {
    const m = { points: 6, failedLast: false };
    expect(drawLayers(fakeContext(), testFrame({ dark, now: 5000 + SETTLE_MS / 2 }), m, 5000)).toBe(true);
    expect(drawLayers(fakeContext(), testFrame({ dark, now: 5000 + SETTLE_MS + 1 }), m, 5000)).toBe(false);
    expect(drawLayers(fakeContext(), testFrame({ dark, now: 5100, reduced: true }), m, 5000)).toBe(false);
    expect(drawLayers(fakeContext(), testFrame({ dark, now: 5100 }), m, null)).toBe(false);
  });
  it('draws without throwing for no points', () => {
    expect(() => drawLayers(fakeContext(), testFrame({ dark }), { points: 0, failedLast: false }, null)).not.toThrow();
  });
});

describe('the boxes', () => {
  const o = overview([dest('u', 'usb'), dest('c', 's3')], [job([{ destination: 'u', lastSuccess: good(H) }, { destination: 'c', last: run({ status: 'failed' }), lastSuccess: good(2 * H) }], { status: 'failed' })]);
  it('the places are a decorative box with their words under them in the page', async () => {
    const { container } = render(<PlacesStrip overview={o} heightClass="h-[170px]" />);
    expect(screen.getByText('The box')).toBeInTheDocument();
    expect(screen.getByText('A disk here')).toBeInTheDocument();
    expect(screen.getByText('Off-site')).toBeInTheDocument();
    expect(screen.getByText(/Failed last run/)).toBeInTheDocument();
    const box = container.querySelector('[aria-hidden="true"]') as HTMLElement;
    expect(box.className).toContain('h-[170px]');
    await waitFor(() => expect(box.querySelector('canvas')).not.toBeNull());
  });
  it('the trip appears for a run, and not for a failure or when calm', async () => {
    const { container, rerender } = render(<TripStrip overview={overview([], [job([], { running: true })])} className="h-[150px]" />);
    await waitFor(() => expect(container.querySelector('canvas')).not.toBeNull());
    rerender(<TripStrip overview={overview([], [job([], { status: 'failed' })])} className="h-[150px]" />);
    expect(container.firstElementChild).toBeNull();
    rerender(<TripStrip overview={overview([], [job([])])} className="h-[150px]" />);
    expect(container.firstElementChild).toBeNull();
  });
  it('the layers show for a backup with restore points and are absent for one with none', async () => {
    const withPoints = job([{ destination: 'c', last: run({ restorePoints: 4 }) }]);
    const { container, rerender } = render(<LayersPicture job={withPoints} className="h-[150px] w-[200px]" />);
    await waitFor(() => expect(container.querySelector('canvas')).not.toBeNull());
    rerender(<LayersPicture job={job([])} className="h-[150px] w-[200px]" />);
    expect(container.firstElementChild).toBeNull();
  });
});
