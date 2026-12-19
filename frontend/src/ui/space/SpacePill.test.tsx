/**
 * @file SpacePill.test.tsx
 * @description The space pill (Frameer's FreePill with Yard's kinds) (free and size in words, orange from 80% used, red over 90%).
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { SpacePill } from './SpacePill';
import type { SpaceSegment } from './kinds';

const seg = (kind: SpaceSegment['kind'], bytes: number): SpaceSegment => ({ kind, label: kind, bytes });

describe('SpacePill', () => {
  const level = (used: number) => {
    const { container, unmount } = render(<SpacePill segments={[seg('files', used)]} total={100} />);
    const v = container.firstElementChild?.getAttribute('data-level');
    unmount();
    return v;
  };
  it('says what is free and the size', () => {
    render(<SpacePill segments={[seg('files', 5.3e12)]} total={8e12} />);
    expect(screen.getByText('2.7 TB').tagName).toBe('B');
    expect(screen.getByText('/ 8 TB').tagName).toBe('EM');
    expect(screen.getByText(/free/)).toBeInTheDocument();
  });
  it('turns orange from 80% used and red over 90%', () => {
    expect([79, 80, 90, 91].map(level)).toEqual(['normal', 'watch', 'watch', 'critical']);
  });
});
