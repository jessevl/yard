/**
 * @file swap.test.ts
 * @description The update swap: the stage for every progress value, status and rollback message, and the drawing (the crate on the van while waiting, the 2.4 s swap that then stops, the faded old container set aside, the lights, the reverse for a rollback, light and dark, 375 px, reduced motion).
 * Used by: the test run.
 */
import { describe, expect, it, vi } from 'vitest';
import * as containerModule from '@/pictures/kit/container';
import * as machines from '@/pictures/kit/machines';
import * as pieces from '@/pictures/kit/pieces';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawSwap, SWAP_MS, type SwapDrawModel } from './drawSwap';
import { swapStage } from './model';

const job = (patch: Record<string, unknown>) => ({ kind: 'app.update', status: 'running', progress: 0, message: '', ...patch }) as Parameters<typeof swapStage>[0];

describe('swapStage', () => {
  it('waits below 50 and swaps from 50', () => {
    expect(swapStage(null)).toBe('waiting');
    expect(swapStage(job({ progress: 3, message: 'Backing up before the update' }))).toBe('waiting');
    expect(swapStage(job({ progress: 49 }))).toBe('waiting');
    expect(swapStage(job({ progress: 50, message: 'Restarting with the new images' }))).toBe('swapping');
    expect(swapStage(job({ progress: 99 }))).toBe('swapping');
  });
  it('is done at 100 or when it succeeded', () => {
    expect(swapStage(job({ progress: 100, status: 'succeeded', message: 'Updated' }))).toBe('done');
    expect(swapStage(job({ progress: 80, status: 'succeeded' }))).toBe('done');
  });
  it('goes back when the update returns to the old images', () => {
    expect(swapStage(job({ progress: 75, message: 'Going back to the previous images' }))).toBe('back');
    expect(swapStage(job({ progress: 75, status: 'failed', message: 'Going back to the previous images' }), 'update', 'rolled_back')).toBe('restored');
    expect(swapStage(job({ progress: 50, status: 'failed' }), 'update', 'rolled_back')).toBe('restored');
  });
  it('only reports a restore when History confirms the rollback', () => {
    const failed = job({ progress: 75, status: 'failed', message: 'Going back to the previous images' });
    expect(swapStage(failed, 'update', 'rollback_failed')).toBe('failed');
    expect(swapStage(failed)).toBe('failed');
    expect(swapStage(job({ progress: 50, status: 'failed' }))).toBe('failed');
    expect(swapStage(job({ progress: 75, status: 'cancelled' }))).toBe('failed');
  });
  it('stays at the gate when the update failed before it restarted anything', () => {
    expect(swapStage(job({ progress: 8, status: 'failed' }))).toBe('waiting');
    expect(swapStage(job({ progress: 3, status: 'cancelled' }))).toBe('waiting');
  });
  it('plays a rollback backwards, also before its job arrives', () => {
    expect(swapStage(null, 'rollback')).toBe('back');
    expect(swapStage(job({ kind: 'app.rollback', progress: 20 }))).toBe('back');
    expect(swapStage(job({ kind: 'app.rollback', progress: 100, status: 'succeeded', message: 'Rolled back' }))).toBe('restored');
    expect(swapStage(job({ kind: 'app.rollback', progress: 20, status: 'failed' }))).toBe('back');
  });
});

const model = (patch: Partial<SwapDrawModel>): SwapDrawModel => ({ stage: 'waiting', colour: 'blue', seenStage: 0, ...patch });

function count(m: SwapDrawModel, now = 0, reduced = false) {
  const container = vi.spyOn(containerModule, 'container');
  const van = vi.spyOn(machines, 'van');
  const lamp = vi.spyOn(pieces, 'lamp');
  const moving = drawSwap(fakeContext(), testFrame({ now, reduced }), m);
  const out = { moving, containers: container.mock.calls.length, vans: van.mock.calls.length, lamps: lamp.mock.calls.map((c) => c[4]) };
  vi.restoreAllMocks();
  return out;
}

describe('drawSwap', () => {
  it.each([false, true])('draws in light and dark (dark: %s) and at 375 px', (dark) => {
    for (const stage of ['waiting', 'swapping', 'done', 'back', 'restored', 'failed'] as const) {
      expect(() => drawSwap(fakeContext(), testFrame({ dark, now: 500, w: 375, h: 140 }), model({ stage }))).not.toThrow();
    }
  });
  it('waits with the crate on the van (a stack of two and one crate), still, with no light', () => {
    expect(count(model({}))).toEqual({ moving: false, containers: 3, vans: 1, lamps: [] });
  });
  it('swaps for 2.4 s from its start and then stops', () => {
    expect(count(model({ stage: 'swapping' }), SWAP_MS / 2).moving).toBe(true);
    expect(count(model({ stage: 'swapping' }), SWAP_MS + 10).moving).toBe(false);
  });
  it('ends with the new container on the stack, the old one aside, a warm light and no crate left on the van', () => {
    // Stack bottom, the old one set aside, the new one on top: three containers, none on the van.
    expect(count(model({ stage: 'swapping' }), SWAP_MS + 10)).toEqual({ moving: false, containers: 3, vans: 1, lamps: ['busy'] });
  });
  it('turns the light green when done', () => {
    expect(count(model({ stage: 'done' }), 99999).lamps).toEqual(['ok']);
  });
  it('shows a red light when the update failed without a confirmed recovery', () => {
    expect(count(model({ stage: 'failed' })).lamps).toEqual(['bad']);
  });
  it('plays the swap backwards for a rollback and ends on the old stack', () => {
    expect(count(model({ stage: 'back' }), SWAP_MS / 2).moving).toBe(true);
    expect(count(model({ stage: 'back' }), SWAP_MS + 10)).toEqual({ moving: false, containers: 3, vans: 1, lamps: [] });
    expect(count(model({ stage: 'restored' })).lamps).toEqual(['ok']);
  });
  it('shows end states and never moves with reduced motion', () => {
    expect(count(model({ stage: 'swapping' }), 100, true)).toEqual({ moving: false, containers: 3, vans: 1, lamps: ['busy'] });
    expect(count(model({ stage: 'back' }), 100, true).moving).toBe(false);
  });
});
