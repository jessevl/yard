/**
 * @file ConfirmDialog.test.tsx
 * @description The shared typed confirmation: the danger button stays off until the word matches (exactly, or in any case when asked), a plain confirmation needs no word, the server's refusal is shown and keeps the dialog open, success closes it unless the caller keeps it, and extra conditions hold the button off.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmDialog } from './ConfirmDialog';

const button = () => screen.getByRole('button', { name: 'Remove volume' });
const field = () => screen.getByLabelText('Type data1 to confirm');

function open(props: Partial<Parameters<typeof ConfirmDialog>[0]> = {}) {
  const onConfirm = vi.fn().mockResolvedValue(null);
  const onClose = vi.fn();
  render(
    <ConfirmDialog title="Remove volume" actionLabel="Remove volume" word="data1" onConfirm={onConfirm} onClose={onClose} {...props}>
      <p>The data is lost.</p>
    </ConfirmDialog>,
  );
  return { onConfirm, onClose };
}

describe('ConfirmDialog', () => {
  it('keeps the button off until the word is typed exactly, then confirms with it and closes', async () => {
    const { onConfirm, onClose } = open();
    expect(button()).toBeDisabled();
    fireEvent.change(field(), { target: { value: 'DATA1' } });
    expect(button()).toBeDisabled();
    fireEvent.change(field(), { target: { value: 'data1' } });
    expect(button()).toBeEnabled();
    fireEvent.click(button());
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(onConfirm).toHaveBeenCalledWith('data1');
  });

  it('accepts any case when asked', () => {
    open({ ignoreCase: true });
    fireEvent.change(field(), { target: { value: ' DATA1 ' } });
    expect(button()).toBeEnabled();
  });

  it('is a plain confirmation without a word', async () => {
    const { onConfirm } = open({ word: undefined });
    expect(screen.queryByLabelText(/to confirm/)).not.toBeInTheDocument();
    fireEvent.click(button());
    await waitFor(() => expect(onConfirm).toHaveBeenCalledWith(''));
  });

  it('shows the refusal in words and stays open', async () => {
    const { onClose } = open({ word: undefined, onConfirm: vi.fn().mockResolvedValue('The volume is in use by Immich.') });
    fireEvent.click(button());
    expect(await screen.findByText('The volume is in use by Immich.')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    expect(button()).toBeEnabled();
  });

  it('stays open after success when the caller keeps it', async () => {
    const { onClose, onConfirm } = open({ word: undefined, keepOpen: true });
    fireEvent.click(button());
    await waitFor(() => expect(onConfirm).toHaveBeenCalled());
    expect(onClose).not.toHaveBeenCalled();
  });

  it('is held off by a condition from the caller', () => {
    open({ word: undefined, disabled: true });
    expect(button()).toBeDisabled();
  });

  it('closes on Cancel without confirming', () => {
    const { onConfirm, onClose } = open();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalled();
    expect(onConfirm).not.toHaveBeenCalled();
  });
});
