import { render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SignInPage } from './SignInPage';

const api = vi.hoisted(() => ({ getHealth: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), getHealth: api.getHealth }));

beforeEach(() => {
  api.getHealth.mockReset().mockResolvedValue({ status: 'ok', version: '0.3.0' });
});

describe('YardAuthShell on the sign-in page', () => {
  it('shows the host, online and the version in the chip', async () => {
    render(<SignInPage />);
    const chip = screen.getByTestId('server-status');
    expect(chip).toHaveTextContent(`${window.location.hostname} · checking…`);
    await waitFor(() => expect(chip).toHaveTextContent(`${window.location.hostname} · online · v0.3.0`));
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Welcome back');
    expect(screen.getByText('Yard answers only on your home network and tailnet.')).toBeInTheDocument();
  });

  it('says offline in the chip when /api/health does not answer', async () => {
    api.getHealth.mockRejectedValue(new Error('down'));
    render(<SignInPage />);
    await waitFor(() => expect(screen.getByTestId('server-status')).toHaveTextContent(`${window.location.hostname} · offline`));
  });

  it('puts the form before the art and hides the art', () => {
    render(<SignInPage />);
    const art = document.querySelector<HTMLElement>('[data-auth-art]');
    if (!art) throw new Error('the sign-in art is missing');
    expect(art).toHaveAttribute('aria-hidden', 'true');
    expect(art).toHaveClass('hidden', 'lg:block');
    expect(art.children.length).toBeGreaterThan(0);
    expect(art.querySelectorAll('.signin-tile')).toHaveLength(6);
    expect(art).toHaveTextContent('Apps, disks, backups and people. All on your box.');
    const form = screen.getByRole('form', { name: 'Sign in' });
    expect(form.compareDocumentPosition(art) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(art.querySelector('[data-testid="auth-mark-tile"]')).not.toBeNull();
  });
});
