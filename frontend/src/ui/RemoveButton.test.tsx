/**
 * @file RemoveButton.test.tsx
 * @description The shared Remove button: label, click, and the blocked state with its reason.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { RemoveButton } from './RemoveButton';

it('asks for a confirmation by its label and calls onRemove', () => {
  const onRemove = vi.fn();
  render(<RemoveButton onRemove={onRemove} />);
  fireEvent.click(screen.getByRole('button', { name: 'Remove…' }));
  expect(onRemove).toHaveBeenCalled();
});

it('is off and points at the reason when blocked', () => {
  render(<RemoveButton onRemove={() => undefined} disabled describedBy="why" />);
  const button = screen.getByRole('button', { name: 'Remove…' });
  expect(button).toBeDisabled();
  expect(button).toHaveAttribute('aria-describedby', 'why');
});
