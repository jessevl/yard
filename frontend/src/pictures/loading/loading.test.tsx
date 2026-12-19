/**
 * @file loading.test.tsx
 * @description Tests of the start screen's stacking containers: three containers are drawn, the drop plays (true) while loading and the stack is complete and still with reduced motion, and the sized box is a decoration.
 */
import { render } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import * as containerModule from '../kit/container';
import { fakeContext, testFrame } from '../kit/test/fakeContext';
import { DROP_MS, dropHeight, drawStacking } from './drawStacking';
import { StackingPicture } from './index';

describe('drawStacking', () => {
  it('draws two containers and the one dropping, in light and dark', () => {
    const spy = vi.spyOn(containerModule, 'container');
    for (const dark of [false, true]) {
      expect(() => drawStacking(fakeContext(), testFrame({ dark, w: 160, h: 120 }))).not.toThrow();
    }
    expect(spy).toHaveBeenCalledTimes(6);
    spy.mockRestore();
  });

  it('plays while loading and rests complete with reduced motion', () => {
    expect(drawStacking(fakeContext(), testFrame({ now: 300 }))).toBe(true);
    expect(drawStacking(fakeContext(), testFrame({ now: 300, reduced: true }))).toBe(false);
    expect(dropHeight(300, true)).toBeCloseTo(0.92);
  });

  it('drops every 1.6 s: high at the start of a cycle, resting on the stack by 0.625 of it', () => {
    expect(dropHeight(0, false)).toBeCloseTo(2.12);
    expect(dropHeight(DROP_MS, false)).toBeCloseTo(2.12);
    expect(dropHeight(DROP_MS * 0.7, false)).toBeCloseTo(0.92);
  });
});

describe('StackingPicture', () => {
  it('is a 160 x 120 decoration', () => {
    const { container } = render(<StackingPicture />);
    const box = container.firstElementChild;
    expect(box).toHaveAttribute('aria-hidden', 'true');
    expect(box).toHaveClass('h-[120px]', 'w-[160px]');
  });
});
