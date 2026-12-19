/**
 * @file ForwardAuthPage.test.tsx
 * @description The forward-auth page asks for one grant for the address in `rd` and goes where the server says; it refuses a missing address and any destination that is not http(s).
 */
import { render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { ForwardAuthPage } from './ForwardAuthPage';
import { readReturnTarget, safeDestination } from './forwardTarget';

beforeEach(() => vi.restoreAllMocks());

describe('ForwardAuthPage', () => {
  it('asks for a grant once and goes to the returned address', async () => {
    const grant = vi.spyOn(api, 'grantForwardAuth').mockResolvedValue('https://docs.local/.yard/auth/callback?code=abc&rd=%2Finbox');
    const go = vi.fn();
    render(<ForwardAuthPage search={`?rd=${encodeURIComponent('https://docs.local/inbox')}`} go={go} />);
    await waitFor(() => expect(go).toHaveBeenCalledWith('https://docs.local/.yard/auth/callback?code=abc&rd=%2Finbox'));
    expect(grant).toHaveBeenCalledTimes(1);
    expect(grant).toHaveBeenCalledWith('https://docs.local/inbox');
  });

  it('says so when there is no address to return to', () => {
    const grant = vi.spyOn(api, 'grantForwardAuth');
    render(<ForwardAuthPage search="" go={vi.fn()} />);
    expect(screen.getByRole('alert')).toHaveTextContent('address to return to is missing');
    expect(grant).not.toHaveBeenCalled();
  });

  it('shows the server message when the grant is refused', async () => {
    vi.spyOn(api, 'grantForwardAuth').mockRejectedValue(new ClientResponseError({ status: 400, response: { message: 'That name has no forward auth.' } }));
    const go = vi.fn();
    render(<ForwardAuthPage search={`?rd=${encodeURIComponent('https://x.local/')}`} go={go} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('That name has no forward auth.');
    expect(go).not.toHaveBeenCalled();
  });

  it('does not follow a destination that is not http(s)', async () => {
    vi.spyOn(api, 'grantForwardAuth').mockResolvedValue('javascript:alert(1)');
    const go = vi.fn();
    render(<ForwardAuthPage search={`?rd=${encodeURIComponent('https://x.local/')}`} go={go} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('cannot follow');
    expect(go).not.toHaveBeenCalled();
  });

  it('reads only absolute http(s) addresses', () => {
    expect(readReturnTarget('?rd=%2Fjust%2Fa%2Fpath')).toBeNull();
    expect(readReturnTarget('?rd=javascript%3Aalert(1)')).toBeNull();
    expect(safeDestination('https://a.local/x')).toBe('https://a.local/x');
  });
});

describe('ForwardAuthPage on its own screen', () => {
  it('shows the plain sign-in screen for a member or the public sign-in name, and says when the person does not have the app', async () => {
    vi.spyOn(api, 'grantForwardAuth').mockRejectedValue(new ClientResponseError({ status: 403, response: { message: 'Your Yard account does not have this app. Ask the person who runs Yard.' } }));
    render(<ForwardAuthPage bare search={`?rd=${encodeURIComponent('https://mail.example.net/')}`} go={vi.fn()} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('does not have this app');
    expect(screen.getByRole('heading', { name: 'Signing you in' })).toBeInTheDocument();
  });
});
