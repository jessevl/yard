/**
 * @file AuthorizePage.test.tsx
 * @description The page a suite app sends the browser to: it sends the app's query once and navigates to the answer, shows the calm no-access page with the owner's name, and shows an error page for a bad link without ever navigating.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { AuthorizePage } from './AuthorizePage';

const QUERY = '?client_id=drift&redirect_uri=https%3A%2F%2Fdrift.local%2Fsuite%2Fcallback&response_type=id_token&response_mode=fragment&scope=openid%20profile%20email&state=st&nonce=no';
const replace = vi.fn();

beforeEach(() => {
  vi.restoreAllMocks();
  replace.mockReset();
  window.history.replaceState({}, '', `/authorize${QUERY}`);
  Object.defineProperty(window, 'location', { configurable: true, value: { ...window.location, search: QUERY, replace } });
  vi.spyOn(api, 'getHealth').mockResolvedValue({ version: 'dev' } as never);
});
afterEach(() => vi.restoreAllMocks());

const refused = (status: number, data: Record<string, unknown>) => new ClientResponseError({ status, response: { message: 'x', data } });

describe('AuthorizePage', () => {
  it('asks once with the whole query and navigates to the answer', async () => {
    const ask = vi.spyOn(api, 'authorizeApp').mockResolvedValue({ redirect: 'https://drift.local/suite/callback#id_token=a.b.c&state=st' });
    render(<AuthorizePage />);
    await waitFor(() => expect(replace).toHaveBeenCalledWith('https://drift.local/suite/callback#id_token=a.b.c&state=st'));
    expect(ask).toHaveBeenCalledTimes(1);
    expect(ask).toHaveBeenCalledWith({ client_id: 'drift', redirect_uri: 'https://drift.local/suite/callback', response_type: 'id_token', response_mode: 'fragment', scope: 'openid profile email', state: 'st', nonce: 'no' });
  });

  it('tells a person without the app to ask the owner, and goes nowhere', async () => {
    vi.spyOn(api, 'authorizeApp').mockRejectedValue(refused(403, { kind: 'no-access', app: 'Drift', owner: 'Jelle' }));
    render(<AuthorizePage />);
    expect(await screen.findByTestId('authorize-no-access')).toBeInTheDocument();
    expect(screen.getByText('You don’t have Drift yet')).toBeInTheDocument();
    expect(screen.getByText('Ask Jelle.')).toBeInTheDocument();
    expect(replace).not.toHaveBeenCalled();
  });

  it('shows an error page for a bad link and never navigates', async () => {
    vi.spyOn(api, 'authorizeApp').mockRejectedValue(refused(400, { kind: 'redirect' }));
    render(<AuthorizePage />);
    expect(await screen.findByTestId('authorize-error')).toBeInTheDocument();
    expect(screen.getByText('Yard did not send you anywhere.')).toBeInTheDocument();
    expect(replace).not.toHaveBeenCalled();
  });
});
