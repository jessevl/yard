/**
 * @file SuiteIcon.test.tsx
 * @description The suite icons: one drawing at every size, found by slug or image, and an image so ids cannot clash.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { SuiteIcon } from './SuiteIcon';
import { suiteIconId } from './suiteIconId';

describe('suiteIconId', () => {
  it('knows a suite app by slug, id or image', () => {
    expect(suiteIconId({ slug: 'drift', image: 'x' })).toBe('drift');
    expect(suiteIconId({ id: 'harbour' })).toBe('harbour');
    expect(suiteIconId({ slug: 'notes', image: 'ghcr.io/jessevl/lighthouse:0.2' })).toBe('lighthouse');
    expect(suiteIconId({ image: 'ghcr.io/jessevl/reel:0.1.0' })).toBe('reel');
    expect(suiteIconId({ slug: 'immich', image: 'ghcr.io/immich-app/server' })).toBeNull();
  });
});

describe('SuiteIcon', () => {
  it('is an image of the same no-backdrop drawing at every size', () => {
    const { rerender } = render(<SuiteIcon id="drift" size={22} />);
    const first = screen.getByTestId('suite-icon-drift').getAttribute('src');
    for (const size of [30, 38, 48, 52, 96]) {
      rerender(<SuiteIcon id="drift" size={size} />);
      expect(screen.getByTestId('suite-icon-drift').getAttribute('src')).toEqual(first);
    }
    expect(screen.getByTestId('suite-icon-drift').tagName).toBe('IMG');
  });
});
