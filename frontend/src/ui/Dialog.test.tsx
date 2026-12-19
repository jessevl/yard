/**
 * @file Dialog.test.tsx
 * @description Dialog: the body is its own scroller (capped to the window) while the footer sits outside it, so a tall body scrolls and the footer stays reachable.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { Dialog } from './Dialog';

describe('Dialog', () => {
  it('scrolls a tall body inside the window and keeps the footer outside the scroller', async () => {
    render(
      <Dialog title="Tall" onClose={vi.fn()} footer={<button type="button">Save</button>}>
        <div style={{ height: 5000 }}>Very tall content</div>
      </Dialog>,
    );
    const body = await screen.findByTestId('dialog-body');
    expect(body.className).toContain('overflow-y-auto');
    expect(body.className).toContain('max-h-[calc(100dvh-');
    expect(body).toHaveTextContent('Very tall content');
    expect(body).not.toContainElement(screen.getByRole('button', { name: 'Save' }));
    expect(screen.getByRole('heading', { name: 'Tall' })).toBeInTheDocument();
  });
});
