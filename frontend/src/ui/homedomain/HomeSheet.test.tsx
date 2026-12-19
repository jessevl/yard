/**
 * @file HomeSheet.test.tsx
 * @description The three-question sheet: the domain with its provider found from the name servers (and the tiles when it is not, or when the lookup does not exist), the token tested live before Next with how many domains it can edit, the provider's own words when it fails, and the sub-name with the app addresses before "Turn on" saves.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { HomeSheet } from './HomeSheet';

const field = (name: string, label: string, secret = false): api.HomeField => ({ name, label, secret, optional: false, multiline: false, default: '', help: '' });
const provider = (id: string, label: string, guided: boolean): api.HomeProvider => ({ id, label, guided, steps: [], scopes: '', zoneIsDomain: false, fields: [field('api_token', 'API token', true)] });
const PROVIDERS = [provider('infomaniak', 'Infomaniak', true), provider('cloudflare', 'Cloudflare', true), provider('porkbun', 'Porkbun', false)];

function open() {
  const onClose = vi.fn();
  render(<HomeSheet providers={PROVIDERS} existing={null} onClose={onClose} />);
  return onClose;
}
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const next = () => fireEvent.click(screen.getByRole('button', { name: 'Next' }));

beforeEach(() => {
  vi.restoreAllMocks();
  useNetworkStore.setState({ yardHost: 'orchard.local', routes: [{ host: 'drift.local' } as api.Route], loaded: true });
  useHomeDomainStore.setState({ status: null, providers: PROVIDERS, error: null, warning: null });
});

describe('Question 1, the domain', () => {
  it('finds the provider from the name servers and lets the person say it is wrong', async () => {
    vi.spyOn(api, 'detectHomeProvider').mockResolvedValue({ provider: 'infomaniak', nameservers: ['ns1.infomaniak.com'] });
    open();
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    type('Your domain', 'verbeek.example');
    expect(await screen.findByTestId('provider-found')).toHaveTextContent('DNS at Infomaniak');
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Not right?' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Cloudflare' }));
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled();
  });

  it('shows the provider tiles when the name servers are unknown or this Yard has no lookup', async () => {
    vi.spyOn(api, 'detectHomeProvider').mockResolvedValue(null);
    open();
    type('Your domain', 'verbeek.example');
    expect(await screen.findByRole('button', { name: 'Infomaniak' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Infomaniak' }));
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled();
  });
});

describe('The whole sheet', () => {
  it('tests the token before Next, says how many domains it can edit, and turns on with the full name', async () => {
    vi.spyOn(api, 'detectHomeProvider').mockResolvedValue({ provider: 'infomaniak', nameservers: [] });
    const test = vi.spyOn(api, 'testHomeDomain').mockResolvedValue({ ok: true, steps: [{ step: 'zone', ok: true, detail: 'verbeek.example' }, { step: 'write', ok: true, detail: '' }, { step: 'delete', ok: true, detail: '' }] });
    vi.spyOn(api, 'listHomeDomains').mockResolvedValue({ listed: true, domains: ['verbeek.example', 'a.nl', 'b.nl'] });
    const save = vi.spyOn(api, 'saveHomeDomain').mockResolvedValue({ homeDomain: { configured: true } as api.HomeDomainStatus });
    const onClose = open();
    type('Your domain', 'verbeek.example');
    await screen.findByTestId('provider-found');
    next();

    expect(screen.getByRole('heading', { name: 'Let Yard edit verbeek.example’s DNS' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    type('API token', 'secret-token');
    expect(await screen.findByText('Infomaniak accepted it: Yard wrote and removed a test record in verbeek.example.')).toBeInTheDocument();
    expect(test).toHaveBeenCalledWith(expect.objectContaining({ provider: 'infomaniak', domain: 'verbeek.example', credentials: { api_token: 'secret-token' } }));
    expect(screen.getByTestId('token-scope')).toHaveTextContent('3 domains');
    expect(screen.getByTestId('token-scope')).toHaveTextContent('limit the token to this domain');
    next();

    expect(screen.getByLabelText('Sub-name')).toHaveValue('home');
    expect(screen.getByText('drift.home.verbeek.example')).toBeInTheDocument();
    expect(screen.getByText('orchard.home.verbeek.example')).toBeInTheDocument();
    expect(screen.getByRole('list', { name: 'What this does' })).toHaveTextContent('only this box with your tailnet');
    fireEvent.click(screen.getByRole('button', { name: 'Turn on' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith({ provider: 'infomaniak', domain: 'home.verbeek.example', credentials: { api_token: 'secret-token' } }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it('shows the provider’s own words when the test fails and keeps Next off', async () => {
    vi.spyOn(api, 'detectHomeProvider').mockResolvedValue({ provider: 'cloudflare', nameservers: [] });
    vi.spyOn(api, 'testHomeDomain').mockResolvedValue({ ok: false, steps: [{ step: 'zone', ok: false, detail: 'zone not found' }] });
    open();
    type('Your domain', 'verbeek.example');
    await screen.findByTestId('provider-found');
    next();
    type('API token', 'bad');
    expect(await screen.findByRole('alert')).toHaveTextContent('Cloudflare did not let Yard find verbeek.example in this Cloudflare account: zone not found');
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Test again' })).toBeInTheDocument();
  });

  it('refuses a sub-name that is not a name', async () => {
    vi.spyOn(api, 'detectHomeProvider').mockResolvedValue({ provider: 'cloudflare', nameservers: [] });
    vi.spyOn(api, 'testHomeDomain').mockResolvedValue({ ok: true, steps: [] });
    vi.spyOn(api, 'listHomeDomains').mockResolvedValue({ listed: false, domains: [] });
    open();
    type('Your domain', 'verbeek.example');
    await screen.findByTestId('provider-found');
    next();
    type('API token', 'x');
    await screen.findByText(/accepted it/);
    next();
    type('Sub-name', 'bad name!');
    expect(screen.getByRole('button', { name: 'Turn on' })).toBeDisabled();
  });
});
