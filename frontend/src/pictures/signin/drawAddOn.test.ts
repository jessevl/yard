/**
 * @file drawAddOn.test.ts
 * @description Each sign-in add-on draws in light and dark without throwing, and never asks for another frame (the floating is CSS).
 */
import { describe, expect, it } from 'vitest';
import { fakeContext, testFrame } from '../kit/test/fakeContext';
import { drawAddOn, type AddOnKind } from './drawAddOn';

const KINDS: AddOnKind[] = ['container-blue', 'container-teal', 'container-purple', 'container-orange', 'jar', 'mailbox'];

describe('drawAddOn', () => {
  it.each(KINDS.flatMap((kind) => [[kind, false], [kind, true]] as const))('draws %s (dark: %s) and stays still', (kind, dark) => {
    const ctx = fakeContext();
    expect(drawAddOn(ctx, testFrame({ dark, w: 80, h: 80 }), kind)).toBe(false);
    expect(ctx.calls.fill).toBeGreaterThan(0);
  });

  it('draws nothing moving with reduced motion', () => {
    expect(drawAddOn(fakeContext(), testFrame({ reduced: true, w: 52, h: 52 }), 'jar')).toBe(false);
  });
});
