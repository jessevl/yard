/**
 * @file cleanup.test.tsx
 * @description Tests of the clean-up picture: the crate count (none when nothing happened, at least one, at most five), the 3 s carry-off that moves and then is still, the clear slab with reduced motion, drawing in light and dark, and the lazy sized box.
 * Used by: the test run.
 */
import { render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as containerModule from '@/pictures/kit/container';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { CARRY_MS, drawCleanup } from './drawCleanup';
import { CleanupPicture } from './index';
import { cratesFor } from './model';

afterEach(() => vi.restoreAllMocks());

describe('cratesFor', () => {
  it('is none when nothing was removed or freed, one for freed space alone, and caps at five', () => {
    expect(cratesFor({ removed: [], freed: 0 })).toBe(0);
    expect(cratesFor({ removed: [], freed: 4_200_000_000 })).toBe(1);
    expect(cratesFor({ removed: [{}, {}, {}], freed: 10 })).toBe(3);
    expect(cratesFor({ removed: Array.from({ length: 40 }, () => ({})), freed: 10 })).toBe(5);
  });
});

describe.each([false, true])('drawCleanup (dark: %s)', (dark) => {
  it('moves for 3 s from its start, then shows the clear slab and is still', () => {
    const spy = vi.spyOn(containerModule, 'container');
    expect(drawCleanup(fakeContext(), testFrame({ dark, now: 1000, w: 375, h: 120 }), 4, 0)).toBe(true);
    expect(spy).toHaveBeenCalledTimes(4);
    spy.mockClear();
    expect(drawCleanup(fakeContext(), testFrame({ dark, now: 2500, w: 375, h: 120 }), 4, 0)).toBe(true);
    spy.mockClear();
    expect(drawCleanup(fakeContext(), testFrame({ dark, now: CARRY_MS + 1, w: 375, h: 120 }), 4, 0)).toBe(false);
    expect(spy).not.toHaveBeenCalled();
  });

  it('shows the slab clear and the van gone with reduced motion', () => {
    const spy = vi.spyOn(containerModule, 'container');
    const c = fakeContext();
    expect(drawCleanup(c, testFrame({ dark, now: 1000, reduced: true }), 5, 0)).toBe(false);
    expect(spy).not.toHaveBeenCalled();
    expect(c.calls.fill).toBeGreaterThan(0);
  });

  it('starts on the first frame it is drawn when it has no start yet', () => {
    expect(drawCleanup(fakeContext(), testFrame({ dark, now: 5000 }), 2)).toBe(true);
  });
});

describe('CleanupPicture', () => {
  it('is a 120 px decoration that brings its canvas once loaded', async () => {
    const { container } = render(<CleanupPicture crates={3} />);
    const box = container.querySelector('[aria-hidden="true"]');
    expect(box).toHaveClass('h-[120px]');
    await waitFor(() => expect(container.querySelector('canvas')).not.toBeNull());
  });
});
