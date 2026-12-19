/**
 * @file switchRow.test.tsx
 * @description A switch row's title is a real label for its switch: clicking the words toggles it, as clicking the switch does.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SwitchRow as HostRow } from '../host/fields';
import { SwitchRow } from './fields';

describe.each([
  ['shares', SwitchRow],
  ['host', HostRow],
])('%s switch row', (_name, Row) => {
  it('toggles when its title is clicked and is named by it', () => {
    const onChange = vi.fn();
    render(<Row label="Time Machine" checked={false} onChange={onChange} />);
    expect(screen.getByRole('switch', { name: 'Time Machine' })).toBeInTheDocument();
    fireEvent.click(screen.getByText('Time Machine'));
    expect(onChange).toHaveBeenCalledWith(true);
  });
});
