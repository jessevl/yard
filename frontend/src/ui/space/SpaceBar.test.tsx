/**
 * @file SpaceBar.test.tsx
 * @description The space bar and its legend: a segment per kind with its words, the meter's values and sr-only description, the level switch at 80 and 90 percent, focus and hover reporting through onActive, and the dots for the room left.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SpaceBar } from './SpaceBar';
import { SpaceLegend } from './SpaceLegend';
import type { SpaceSegment } from './kinds';

const TB = 1e12;
const segs: SpaceSegment[] = [
  { kind: 'appData', label: 'App data', bytes: 0.3 * TB },
  { kind: 'files', label: 'Files', bytes: 2.4 * TB },
];

describe('SpaceBar', () => {
  it('is a meter with the used bytes and a description listing every segment', () => {
    render(<SpaceBar segments={segs} total={8 * TB} />);
    const meter = screen.getByRole('meter', { name: 'Space used' });
    expect(meter).toHaveAttribute('aria-valuenow', String(2.7 * TB));
    expect(meter).toHaveAttribute('aria-valuemax', String(8 * TB));
    const description = document.getElementById(meter.getAttribute('aria-describedby') ?? '');
    expect(description).toHaveTextContent('App data 300 GB, Files 2.4 TB');
    expect(description).toHaveClass('sr-only');
  });
  it('draws a focusable segment per kind sized by its share, and the room left as dots', () => {
    const { container } = render(<SpaceBar segments={segs} total={8 * TB} height={14} />);
    const parts = screen.getAllByTestId('bar-segment');
    expect(parts.map((p) => p.getAttribute('aria-label'))).toEqual(['App data: 300 GB', 'Files: 2.4 TB']);
    expect(parts[1]).toHaveAttribute('tabindex', '0');
    expect((parts[1] as HTMLElement).style.background).toBe('var(--lv)');
    expect((parts[1] as HTMLElement).style.width).toMatch(/^30(\.0+\d*)?%$/);
    expect(container.querySelector('.fr-free')).not.toBeNull();
    expect((container.querySelector('[role="meter"]') as HTMLElement).style.height).toBe('14px');
  });
  it('switches the level colour at 80 and 90 percent', () => {
    const level = (used: number) => {
      const { container, unmount } = render(<SpaceBar segments={[{ kind: 'files', label: 'Files', bytes: used }]} total={100} />);
      const v = container.querySelector('[role="meter"]')?.getAttribute('data-level');
      unmount();
      return v;
    };
    expect([79, 80, 90, 91].map(level)).toEqual(['normal', 'watch', 'watch', 'critical']);
  });
  it('reports the segment under hover or focus and null when it leaves', () => {
    const onActive = vi.fn();
    render(<SpaceBar segments={segs} total={8 * TB} onActive={onActive} />);
    const files = screen.getByLabelText('Files: 2.4 TB');
    fireEvent.mouseEnter(files);
    expect(onActive).toHaveBeenLastCalledWith(segs[1]);
    fireEvent.mouseLeave(files);
    expect(onActive).toHaveBeenLastCalledWith(null);
    fireEvent.focus(files);
    expect(onActive).toHaveBeenLastCalledWith(segs[1]);
    fireEvent.blur(files);
    expect(onActive).toHaveBeenLastCalledWith(null);
  });
  it('has no description when empty', () => {
    render(<SpaceBar segments={[]} total={8 * TB} />);
    expect(screen.getByRole('meter')).not.toHaveAttribute('aria-describedby');
  });
});

describe('SpaceLegend', () => {
  it('names each kind with its size in bold', () => {
    render(<SpaceLegend segments={segs} total={8 * TB} />);
    expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toEqual(['App data 300 GB', 'Files 2.4 TB']);
    expect(screen.getByText('2.4 TB').tagName).toBe('B');
  });
});
