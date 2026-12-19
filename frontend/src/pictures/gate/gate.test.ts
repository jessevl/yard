/**
 * @file gate.test.ts
 * @description The gate with its van: one crate per app with an update (at most five), the van only when something waits, two still bays, light and dark, 375 px. Always still.
 * Used by: the test run.
 */
import { describe, expect, it, vi } from 'vitest';
import * as containerModule from '@/pictures/kit/container';
import * as machines from '@/pictures/kit/machines';
import type { ColourKey } from '@/pictures/kit/palette';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawGate } from './drawGate';

function draw(crates: ColourKey[], o: { dark?: boolean; w?: number; h?: number } = {}) {
  const container = vi.spyOn(containerModule, 'container');
  const van = vi.spyOn(machines, 'van');
  const moving = drawGate(fakeContext(), testFrame({ dark: o.dark, w: o.w ?? 400, h: o.h ?? 150 }), crates);
  const out = { moving, containers: container.mock.calls.length, vans: van.mock.calls.length };
  vi.restoreAllMocks();
  return out;
}

describe('drawGate', () => {
  it('draws the empty gate with no van: only the four containers of the two bays', () => {
    expect(draw([])).toEqual({ moving: false, containers: 4, vans: 0 });
  });
  it('carries one crate per app', () => {
    expect(draw(['blue', 'purple', 'teal'])).toEqual({ moving: false, containers: 7, vans: 1 });
    expect(draw(['drift'])).toMatchObject({ containers: 5, vans: 1 });
  });
  it('carries at most five crates', () => {
    expect(draw(Array<ColourKey>(8).fill('green')).containers).toBe(9);
  });
  it.each([false, true])('draws in light and dark (dark: %s) and at 375 px', (dark) => {
    expect(() => draw(['orange', 'pink'], { dark, w: 375, h: 150 })).not.toThrow();
  });
});
