/**
 * @file build.test.ts
 * @description The build picture: the stage of every job status and progress boundary, and the drawing (planks laid one by one and then held, walls that rise and stop, the light of each stage, the failed half-built container, light and dark, 375 px, reduced motion).
 * Used by: the test run.
 */
import { describe, expect, it, vi } from 'vitest';
import * as containerModule from '@/pictures/kit/container';
import * as pieces from '@/pictures/kit/pieces';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawBuild, PLANK_MS, RISE_MS, type BuildDrawModel } from './drawBuild';
import { buildStage } from './model';

const job = (status: string, progress: number) => ({ status, progress }) as Parameters<typeof buildStage>[0];

describe('buildStage', () => {
  it('follows the progress of a running job', () => {
    expect(buildStage(null)).toBe('pull');
    expect(buildStage(job('queued', 0))).toBe('pull');
    expect(buildStage(job('running', 0))).toBe('pull');
    expect(buildStage(job('running', 54.9))).toBe('pull');
    expect(buildStage(job('running', 55))).toBe('create');
    expect(buildStage(job('running', 94))).toBe('create');
    expect(buildStage(job('running', 95))).toBe('health');
    expect(buildStage(job('running', 99))).toBe('health');
  });
  it('ends in done or failed by status, whatever the progress', () => {
    expect(buildStage(job('succeeded', 40))).toBe('done');
    expect(buildStage(job('failed', 70))).toBe('failed');
    expect(buildStage(job('cancelled', 10))).toBe('failed');
  });
});

const model = (patch: Partial<BuildDrawModel>): BuildDrawModel => ({ stage: 'pull', colour: 'orange', seenStage: 0, ...patch });

describe.each([false, true])('drawBuild (dark: %s)', (dark) => {
  it('lays a plank every 1.2 s, then holds at 9 of 10 and stops moving', () => {
    const boxes = (now: number) => {
      const ctx = fakeContext();
      const moving = drawBuild(ctx, testFrame({ dark, now }), model({}));
      return { moving, box: ctx.calls.fill ?? 0 };
    };
    const base = boxes(0);
    expect(base.moving).toBe(true);
    const three = boxes(3 * PLANK_MS + 10);
    const each = (three.box - base.box) / 3;
    expect(each).toBeGreaterThan(0);
    const held = boxes(20 * PLANK_MS);
    expect(held.moving).toBe(false);
    expect(held.box - base.box).toBe(each * 9);
  });

  it('shows the end state with reduced motion and when the stage has no start', () => {
    expect(drawBuild(fakeContext(), testFrame({ dark, reduced: true }), model({}))).toBe(false);
    expect(drawBuild(fakeContext(), testFrame({ dark, now: 5 }), model({ seenStage: null }))).toBe(false);
    expect(drawBuild(fakeContext(), testFrame({ dark, reduced: true }), model({ stage: 'create' }))).toBe(false);
  });

  it('raises the walls over 1.2 s, then stops', () => {
    const create = model({ stage: 'create' });
    expect(drawBuild(fakeContext(), testFrame({ dark, now: RISE_MS / 2 }), create)).toBe(true);
    expect(drawBuild(fakeContext(), testFrame({ dark, now: RISE_MS + 50 }), create)).toBe(false);
  });
});

describe('the container and its light', () => {
  const lights = (m: BuildDrawModel, now = 99999) => {
    const container = vi.spyOn(containerModule, 'container');
    const lamp = vi.spyOn(pieces, 'lamp');
    drawBuild(fakeContext(), testFrame({ now }), m);
    const out = { containers: container.mock.calls.length, lamps: lamp.mock.calls.map((c) => c[4]) };
    vi.restoreAllMocks();
    return out;
  };
  it('draws no container while pulling', () => {
    expect(lights(model({}))).toEqual({ containers: 0, lamps: [] });
  });
  it('has no light until the walls stand, then warm white (busy)', () => {
    expect(lights(model({ stage: 'create' }), RISE_MS / 2).lamps).toEqual([]);
    expect(lights(model({ stage: 'create' }), 0).lamps).toEqual([]);
    expect(lights(model({ stage: 'create' })).lamps).toEqual(['busy']);
    expect(lights(model({ stage: 'health' })).lamps).toEqual(['busy']);
  });
  it('turns green when done, red when it failed', () => {
    expect(lights(model({ stage: 'done' })).lamps).toEqual(['ok']);
    expect(lights(model({ stage: 'failed', reached: 'health' }))).toEqual({ containers: 1, lamps: ['bad'] });
  });
  it('keeps a failed pull as a floor with a red light and no walls', () => {
    expect(lights(model({ stage: 'failed', reached: 'pull' }))).toEqual({ containers: 0, lamps: ['bad'] });
  });
  it('draws at 375 px without throwing', () => {
    expect(() => drawBuild(fakeContext(), testFrame({ w: 375, h: 140 }), model({ stage: 'done' }))).not.toThrow();
  });
});
