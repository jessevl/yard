/**
 * @file StatusChip.test.tsx
 * @description The chip draws its hue's fill and ink with an icon and a word; icon-only chips and dots carry the word as their accessible name.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { appStatus } from './status';
import { StatusChip, StatusDot } from './StatusChip';

describe('StatusChip', () => {
  it('shows the word and an icon in the hue', () => {
    render(<StatusChip status={appStatus('restarting')} />);
    const chip = screen.getByText('Restarting');
    expect(chip).toHaveAttribute('data-tone', 'warn');
    expect(chip).toHaveAttribute('data-icon', 'restart');
    expect(chip.getAttribute('style')).toContain('var(--hue-orange-fill)');
    expect(chip.querySelector('svg')).not.toBeNull();
  });

  it('says which disk a waiting app needs, in orange with an icon', () => {
    render(<StatusChip status={appStatus('waiting', ['data1'])} />);
    const chip = screen.getByText('Waiting for disk data1');
    expect(chip).toHaveAttribute('data-tone', 'warn');
    expect(chip).toHaveAttribute('data-icon', 'alert');
    expect(chip.getAttribute('style')).toContain('var(--hue-orange-fill)');
    expect(chip.querySelector('svg')).not.toBeNull();
  });

  it('names several disks and falls back to the plain word without any', () => {
    expect(appStatus('waiting', ['data1', 'data2']).label).toBe('Waiting for disks data1 and data2');
    expect(appStatus('waiting').label).toBe('Waiting for disk');
  });

  it('names an icon-only chip and a labelled dot', () => {
    render(
      <>
        <StatusChip status={appStatus('failed')} iconOnly />
        <StatusDot tone="ok" label="Running" />
      </>,
    );
    expect(screen.getByRole('img', { name: 'Failed' })).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'Running' }).getAttribute('style')).toContain('var(--hue-green-stroke)');
  });
});
