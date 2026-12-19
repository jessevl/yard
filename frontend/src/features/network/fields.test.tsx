/**
 * @file fields.test.tsx
 * @description A Network switch row toggles when its title is clicked, not only the small switch.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SwitchRow } from './fields';

describe('SwitchRow', () => {
  it('toggles from its title and keeps its name', () => {
    const onChange = vi.fn();
    render(<SwitchRow label="Reach it from home" checked={false} onChange={onChange} />);
    fireEvent.click(screen.getByText('Reach it from home'));
    expect(onChange).toHaveBeenCalledWith(true);
    expect(screen.getByRole('switch', { name: 'Reach it from home' })).toBeInTheDocument();
  });
});
