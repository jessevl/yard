/**
 * @file CleanUp.picture.test.tsx
 * @description The clean-up result dialog carries a picture of the freed space only when something was removed or freed; its words ("Freed X") stay the dialog's.
 * Used by: the test run.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ResultDialog } from './CleanUp';

describe('ResultDialog picture', () => {
  it('shows the van picture beside the freed words', async () => {
    render(<ResultDialog title="Remove unused images" result={{ removed: [{ id: 'a', name: 'a', size: 1, detail: '' }], skipped: [], freed: 4_200_000_000 }} onClose={() => undefined} />);
    const result = screen.getByTestId('prune-result');
    expect(result).toHaveTextContent('freed 4.2 GB');
    expect(result.querySelector('[aria-hidden="true"]')).not.toBeNull();
    await waitFor(() => expect(result.querySelector('canvas')).not.toBeNull());
  });

  it('shows no picture when nothing needed removing', () => {
    render(<ResultDialog title="Remove unused images" result={{ removed: [], skipped: [], freed: 0 }} onClose={() => undefined} />);
    const result = screen.getByTestId('prune-result');
    expect(result).toHaveTextContent('Nothing needed removing.');
    expect(result.querySelector('[aria-hidden="true"]')).toBeNull();
  });
});
