/**
 * @file YardMark.working.test.tsx
 * @description The mark's beat: `data-working` while Yard is busy, and a negative animation delay set from `performance.now() % 2200` the moment it turns on, so the crane and the mark share one phase. Idle, no delay is set.
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { YardMark } from './YardMark';

const css = readFileSync('src/styles/yard-motion.css', 'utf8');

afterEach(() => vi.restoreAllMocks());

describe('YardMark working', () => {
  it('sets the beat delay from the clock when it starts working', () => {
    vi.spyOn(performance, 'now').mockReturnValue(5000);
    const { container, rerender } = render(<YardMark size={38} />);
    const mark = container.querySelector<HTMLElement>('.yard-mark');
    expect(mark?.dataset.working).toBeUndefined();
    expect(mark?.style.getPropertyValue('--beat-delay')).toBe('');
    rerender(<YardMark size={38} working />);
    expect(mark?.dataset.working).toBe('true');
    expect(mark?.style.getPropertyValue('--beat-delay')).toBe('-600ms');
  });

  it('keeps the bob rule on the beat variable', () => {
    expect(css).toContain('animation-delay: var(--beat-delay, 0s)');
  });
});
