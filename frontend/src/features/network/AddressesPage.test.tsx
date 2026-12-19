/**
 * @file AddressesPage.test.tsx
 * @description Addresses: the offer with the recommended domain beside the .local name, the five stations of a saved domain with the cards under them, "This device opens it" and the app addresses once the name works, the .local fallback folded while a domain is set, and the trust card (shown for .local-only boxes).
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { AddressesPage } from './AddressesPage';

const NONE = {
  configured: false, domain: '', provider: '', providerLabel: '', credentialsSet: false, apps: [],
  cert: { state: 'none', staging: false, issuer: '', validUntil: '', error: '' },
  record: { state: 'pending', error: '', value: '', checkedAt: '', publicResolves: false, routerResolves: false, rebindingHint: '', nameProblems: [], nameHint: '', parentWildcard: '', cacheNote: '', manual: null },
  tailscale: { running: false, route: '', advertised: false, approved: false, adminUrl: '', error: '' },
  hideHomeHttp: false, hideCATrust: false, error: '', appsPending: [],
} as unknown as api.HomeDomainStatus;

const GREEN = {
  ...NONE, configured: true, domain: 'home.example.com', provider: 'cloudflare', providerLabel: 'Cloudflare', credentialsSet: true,
  apps: [{ app: 'yard', host: 'orchard.home.example.com' }, { app: 'drift', host: 'drift.home.example.com' }],
  cert: { state: 'production', staging: false, issuer: 'x', validUntil: '2027-03-03T10:00:00Z', error: '' },
  record: { ...NONE.record, state: 'ok', value: '192.168.1.5', publicResolves: true, routerResolves: true },
  tailscale: { running: true, route: '192.168.1.5/32', advertised: true, approved: true, adminUrl: 'https://login.tailscale.com/admin/machines', error: '' },
  hideHomeHttp: true, hideCATrust: true,
} as api.HomeDomainStatus;

function setup(status: api.HomeDomainStatus, owner = true) {
  useAuthStore.setState({ me: { id: 'u1', owner } as never });
  vi.spyOn(api, 'getHomeDomain').mockResolvedValue(status);
  vi.spyOn(api, 'listHomeProviders').mockResolvedValue([]);
  vi.spyOn(api, 'getCaInfo').mockRejectedValue(new Error('not ready'));
  vi.spyOn(api, 'getNetworkStatus').mockResolvedValue({ proxyRunning: true, yardHost: 'orchard.local' } as api.NetworkStatus);
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
  useHomeDomainStore.setState({ status, providers: [], error: null, warning: null });
  useNetworkStore.setState({ yardHost: 'orchard.local', loaded: true, status: { hideCATrust: status.hideCATrust, hideHomeHttp: status.hideHomeHttp } as never });
  // The browser check: the name opens.
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({}));
}

beforeEach(() => vi.restoreAllMocks());
afterEach(() => vi.unstubAllGlobals());

describe('Addresses, not set up', () => {
  it('offers the domain beside what there is today, to the owner only', () => {
    setup(NONE);
    const { unmount } = render(<AddressesPage />);
    expect(screen.getByRole('region', { name: 'Today' })).toHaveTextContent('orchard.local');
    expect(screen.getByRole('region', { name: 'Recommended' })).toHaveTextContent('orchard.home.your-domain');
    expect(screen.getByRole('button', { name: 'Use my domain' })).toBeInTheDocument();
    expect(screen.getByTestId('local-names')).toHaveTextContent('Local names');
    unmount();
    setup(NONE, false);
    render(<AddressesPage />);
    expect(screen.queryByRole('button', { name: 'Use my domain' })).toBeNull();
    expect(screen.getByText('Only the owner can set this up.')).toBeInTheDocument();
  });

  it('keeps the trust steps behind "Trust on a device"', () => {
    setup(NONE);
    render(<AddressesPage />);
    expect(screen.queryByText('Trust Yard on your devices')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Trust on a device' }));
    expect(screen.getByText('Trust Yard on your devices')).toBeInTheDocument();
  });
});

describe('Addresses, set up', () => {
  it('shows five green stations, the working chip, this device and the app addresses', async () => {
    setup(GREEN);
    render(<AddressesPage />);
    expect(screen.getByTestId('home-summary')).toHaveTextContent('home.example.com');
    expect(screen.getByText('Working at home and away')).toBeInTheDocument();
    const stations = screen.getByRole('list', { name: 'Setup progress' });
    expect(within(stations).getAllByRole('listitem').map((li) => li.getAttribute('data-state'))).toEqual(['done', 'done', 'done', 'done', 'done']);
    expect(within(stations).getByText('Until 3 Mar 2027')).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId('this-device')).toHaveAttribute('data-result', 'ok'));
    expect(fetch).toHaveBeenCalledWith('https://orchard.home.example.com/', expect.objectContaining({ mode: 'no-cors' }));
    expect(screen.getByRole('link', { name: 'drift.home.example.com' })).toHaveAttribute('href', 'https://drift.home.example.com');
    expect(screen.getByTestId('local-names')).toHaveTextContent('Without internet');
  });

  it('says plainly when this device does not open the name, and shows a QR for the phone', async () => {
    setup(GREEN);
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    render(<AddressesPage />);
    await waitFor(() => expect(screen.getByTestId('this-device')).toHaveAttribute('data-result', 'failed'));
    expect(screen.getByText('This device does not open it yet')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Check my phone (QR)' }));
    expect(await screen.findByAltText(/QR code of orchard.home.example.com/)).toBeInTheDocument();
    expect(screen.getByText('https://orchard.home.example.com/network/addresses?check=1')).toBeInTheDocument();
  });

  it('gives each waiting station one card: Yard is on it, or your turn with its action', () => {
    const waiting = {
      ...GREEN,
      cert: { ...GREEN.cert, state: 'pending', validUntil: '' },
      record: { ...GREEN.record, routerResolves: false, rebindingHint: 'Allow home.example.com in your router.' },
      tailscale: { ...GREEN.tailscale, approved: false },
      appsPending: [{ app: 'drift', name: 'Drift' }],
    } as api.HomeDomainStatus;
    setup(waiting);
    render(<AddressesPage />);
    expect(screen.getByText('2 things to do')).toBeInTheDocument();
    const cards = screen.getByRole('list', { name: 'What is left' });
    expect(within(cards).getByText('Yard is on it: certificate')).toBeInTheDocument();
    expect(within(cards).getByText('Your turn: let your router hand out the name')).toBeInTheDocument();
    expect(within(cards).getByRole('link', { name: /Open Tailscale admin/ })).toHaveAttribute('href', 'https://login.tailscale.com/admin/machines');
    // The apps card waits for the stations before it.
    expect(within(cards).queryByText('Last step: move your apps to the new names')).toBeNull();
    fireEvent.click(within(cards).getByRole('button', { name: 'FRITZ!Box' }));
    expect(within(cards).getByRole('status')).toHaveTextContent('DNS rebind protection');
  });

  it('asks before moving the apps, naming the cost', async () => {
    setup({ ...GREEN, appsPending: [{ app: 'drift', name: 'Drift' }, { app: 'harbour', name: 'Harbour' }] } as api.HomeDomainStatus);
    const apply = vi.spyOn(api, 'applyHomeApps').mockResolvedValue('j1');
    render(<AddressesPage />);
    expect(screen.getByText('1 thing to do')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Move apps now' }));
    expect(screen.getByRole('dialog')).toHaveTextContent('Drift, Harbour restart once');
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Move apps now' }));
    await waitFor(() => expect(apply).toHaveBeenCalled());
  });

  it('checks again through the server and falls back to reading when this Yard has no re-check', async () => {
    setup(GREEN);
    const check = vi.spyOn(api, 'checkHomeDomain').mockResolvedValue(null);
    const read = vi.spyOn(api, 'getHomeDomain');
    render(<AddressesPage />);
    read.mockClear();
    fireEvent.click(screen.getAllByRole('button', { name: 'Check again' })[0] as HTMLElement);
    await waitFor(() => expect(check).toHaveBeenCalled());
    await waitFor(() => expect(read).toHaveBeenCalled());
  });

  it('is read only for an admin who is not the owner', () => {
    setup(GREEN, false);
    render(<AddressesPage />);
    expect(screen.getByText('Only the owner can change this.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Replace token' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Address actions' })).toBeNull();
  });
});
