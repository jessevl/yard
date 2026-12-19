/**
 * @file InternetPage.test.tsx
 * @description From the internet in its three states: nothing open (what opening takes, "Open an app…" picks a route and opens the sheet), opening (the stations, the one "Your turn" card with the port and this box's address, "Check again" and the phone QR) and open (each app with Close, "Close all" with a confirm, the sign-in row with the certificate authority in its menu, and the public address with Change).
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { InternetPage } from './InternetPage';

const ROUTE: api.Route = {
  id: 'r1', host: 'jellyfin.local', app: 'jellyfin', target: 'jellyfin:8096', home: true, tailnet: true, public: false, forwardAuth: true, rateLimit: false,
  checklist: { appLogin: false, adminBlocked: false }, homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: false, items: [] },
};
const PUB = (router: 'ok' | 'unknown'): api.Route => ({
  ...ROUTE, id: 'r2', host: 'jellyfin.example.net', public: true, forwardAuth: false, checklist: { appLogin: true, adminBlocked: true },
  publicStatus: {
    name: { state: 'ok', detail: '' },
    certificate: { state: 'issued', method: 'dns-01', detail: 'Valid until 3 Mar 2027.' },
    router: { state: router, detail: '' },
    reachable: { state: router === 'ok' ? 'yes' : 'unknown', detail: '' },
    checkedAt: '',
  },
});
const IP: api.PublicIp = { address: '203.0.113.9', source: 'tailscale', lookupUrl: 'https://ifconfig.co/ip', defaultLookupUrl: 'https://ifconfig.co/ip', manual: '', checkedAt: '', error: '' };

beforeEach(() => {
  vi.restoreAllMocks();
  useNetworkStore.setState({ yardHost: 'orchard.local', routes: [], status: null, gate: { enabled: false, host: '', url: '', paths: [], publicRoutes: [] }, steps: null, certificates: null, publicIp: null, checks: {}, loaded: true, error: null, warning: null });
  vi.spyOn(api, 'getCertificates').mockResolvedValue([]);
  vi.spyOn(api, 'getPublicIp').mockResolvedValue(IP);
  vi.spyOn(api, 'getPublicSteps').mockResolvedValue({ lanAddresses: ['192.168.1.43'], ports: [443], dns01: true, steps: ['Forward TCP 443 to it.'] });
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
  vi.spyOn(api, 'getNetworkStatus').mockRejectedValue(new Error('no status'));
});

describe('From the internet, nothing open', () => {
  it('says what opening takes and picks a route to open', async () => {
    useNetworkStore.setState({ routes: [ROUTE] });
    render(<InternetPage />);
    expect(screen.getByRole('heading', { name: 'Nothing is open to the internet' })).toBeInTheDocument();
    expect(screen.getByText(/You forward one port on your router: 443/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Open an app…' }));
    const pick = await screen.findByRole('dialog', { name: 'Open which app?' });
    fireEvent.click(within(pick).getByRole('button', { name: /Jellyfin/ }));
    expect(await screen.findByRole('dialog', { name: 'Open Jellyfin to the internet?' })).toBeInTheDocument();
  });

  it('offers the sign-in row with Set up while the gate is off', () => {
    render(<InternetPage />);
    expect(screen.getByTestId('gate-summary')).toHaveTextContent('Off');
    expect(screen.getByRole('button', { name: 'Set up' })).toBeInTheDocument();
  });
});

describe('From the internet, opening', () => {
  it('asks for the router step with the port and this box’s address, checks, and shows the phone QR', async () => {
    const check = vi.spyOn(api, 'checkPublic').mockResolvedValue({ host: 'jellyfin.example.net', dns: 'ok', cert: 'ok', reachable: 'no', detail: 'Nothing answered at the name.', checkedAt: '2026-12-03T12:00:00Z' });
    vi.mocked(api.listRoutes).mockResolvedValue({ yardHost: 'orchard.local', routes: [ROUTE, PUB('unknown')] });
    useNetworkStore.setState({ routes: [ROUTE, PUB('unknown')] });
    render(<InternetPage />);
    expect(screen.getByRole('heading', { name: 'Opening jellyfin.example.net' })).toBeInTheDocument();
    const stations = screen.getByRole('list', { name: 'Opening progress' });
    expect(within(stations).getByText('Router').closest('li')).toHaveAttribute('data-state', 'you');
    const card = document.querySelector('[data-todo="router"]') as HTMLElement;
    await waitFor(() => expect(card).toHaveTextContent('192.168.1.43'));
    expect(card).toHaveTextContent('Port 80 isn’t needed');
    fireEvent.click(within(card).getByRole('button', { name: 'UniFi' }));
    expect(within(card).getByRole('status')).toHaveTextContent('Port Forwarding');
    fireEvent.click(within(card).getByRole('button', { name: 'Check again' }));
    await waitFor(() => expect(check).toHaveBeenCalledWith('jellyfin.example.net'));
    expect(await within(card).findByTestId('check-result')).toHaveTextContent('not proof');
    fireEvent.click(within(card).getByRole('button', { name: /Try from my phone/ }));
    expect(screen.getByTestId('public-qr')).toBeInTheDocument();
  });

  it('says port 80 too when the fallback needs it', async () => {
    vi.mocked(api.getPublicSteps).mockResolvedValue({ lanAddresses: ['192.168.1.43'], ports: [80, 443], dns01: false, steps: [] });
    useNetworkStore.setState({ routes: [PUB('unknown')] });
    render(<InternetPage />);
    await waitFor(() => expect(document.querySelector('[data-todo="router"]')).toHaveTextContent('80 and 443'));
  });
});

describe('From the internet, open', () => {
  it('lists the public apps with how they are guarded and closes one after asking', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: ROUTE });
    useNetworkStore.setState({ routes: [ROUTE, PUB('ok')] });
    render(<InternetPage />);
    expect(screen.getByRole('heading', { name: '1 app is open to the internet' })).toBeInTheDocument();
    const row = screen.getByTestId('public-jellyfin.example.net');
    expect(row).toHaveTextContent('App’s own login');
    fireEvent.click(within(row).getByRole('button', { name: 'Close jellyfin.example.net' }));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Close it' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r2', expect.objectContaining({ public: false })));
  });

  it('closes everything after one confirm', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: ROUTE });
    useNetworkStore.setState({ routes: [PUB('ok'), { ...PUB('ok'), id: 'r3', host: 'b.example.net' }] });
    render(<InternetPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Close all' }));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Close all' }));
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
  });

  it('shows the public address and changes it', async () => {
    const save = vi.spyOn(api, 'savePublicIp').mockResolvedValue({ ...IP, source: 'manual', manual: '198.51.100.7', address: '198.51.100.7' });
    useNetworkStore.setState({ routes: [PUB('ok')] });
    render(<InternetPage />);
    await waitFor(() => expect(screen.getByTestId('public-ip')).toHaveTextContent('203.0.113.9 · via Tailscale'));
    fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Fixed address'), { target: { value: '198.51.100.7' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith({ manual: '198.51.100.7', lookupUrl: '' }));
    await waitFor(() => expect(screen.getByTestId('public-ip')).toHaveTextContent('198.51.100.7 · fixed'));
  });

  it('keeps the certificate authority under the sign-in row’s menu, and the certificate dates reachable', async () => {
    vi.mocked(api.getCertificates).mockResolvedValue([{ domain: 'jellyfin.example.net', issuer: 'R11', notBefore: '2026-10-01T00:00:00Z', notAfter: '2027-03-03T00:00:00Z' }]);
    useNetworkStore.setState({ routes: [PUB('ok')], status: { acme: { directory: '', default: true, email: '' } } as api.NetworkStatus });
    render(<InternetPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Sign in from the internet actions' }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Certificate authority…' }));
    expect(await screen.findByRole('dialog', { name: 'Certificate authority' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('list', { name: 'Certificates' })).toHaveTextContent('Valid until 3 Mar 2027 · R11'));
  });
});
