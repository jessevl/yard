/**
 * @file NetworkPictures.test.tsx
 * @description The pictures of the Network screens and Overview's reach card: the clay rings at the head of Routes (reading the apps list for their colours), the tunnel at the head of Away from home, the gate on From the internet (once an app is open) with the soonest end date in words, and certificates loaded on From the internet and on the reach card.
 * Used by: the test run.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { NetworkStatus, Route, RouteCertificate, TailscaleStatus } from '@/api';
import { ReachCard } from '@/features/overview/ReachCard';
import { useAppsStore } from '@/stores/appsStore';
import { useHostStore } from '@/stores/hostStore';
import { useNetworkStore } from '@/stores/networkStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { AwayPage } from './AwayPage';
import { InternetPage } from './InternetPage';
import { RoutesTab } from './RoutesTab';

const api = vi.hoisted(() => ({
  getCertificates: vi.fn(),
  getPublicIp: vi.fn(() => Promise.resolve({ address: '203.0.113.9', source: 'tailscale', lookupUrl: '', defaultLookupUrl: '', manual: '', checkedAt: '', error: '' })),
  getPublicSteps: vi.fn(() => Promise.resolve({ lanAddresses: ['192.168.1.5'], ports: [443], dns01: true, steps: [] })),
  getTailscale: vi.fn(() => new Promise(() => undefined)),
  getHostCurrent: vi.fn(() => new Promise(() => undefined)),
  getHostSummary: vi.fn(() => new Promise(() => undefined)),
  getHostHistory: vi.fn(() => new Promise(() => undefined)),
  getStorageSummary: vi.fn(() => new Promise(() => undefined)),
  subscribeTopic: vi.fn(() => () => undefined),
  listApps: vi.fn(() => new Promise(() => undefined)),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const DAY = 86_400_000;
const OPEN = { name: { state: 'ok', detail: '' }, certificate: { state: 'issued', detail: '', method: 'dns-01' }, router: { state: 'ok', detail: '' }, reachable: { state: 'yes', detail: '' }, checkedAt: '' };
const route = (host: string, pub: boolean) => ({ id: host, host, app: 'a', target: 'a:80', home: true, tailnet: false, public: pub, forwardAuth: false, rateLimit: false, checklist: { appLogin: false, adminBlocked: false },
  homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: false, items: [] }, ...(pub ? { publicStatus: OPEN } : {}) }) as Route;
const status = { proxyRunning: true, error: '', applied: '', yardHost: 'orchard.local', names: ['orchard.local'], namesSetup: { state: 'ready', error: '', job: '' }, acme: { directory: '', default: true, email: '' }, problems: {} } as NetworkStatus;
const ts = (state: string) => ({ installed: true, state, authURL: '', tailnet: 't', name: 'orchard.ts.net', https: true, certReady: true, devices: [] }) as TailscaleStatus;
const cert = (domain: string, days: number): RouteCertificate => ({ domain, issuer: 'x', notBefore: new Date(Date.now() - 30 * DAY).toISOString(), notAfter: new Date(Date.now() + days * DAY).toISOString() });

beforeEach(() => {
  vi.clearAllMocks();
  api.getCertificates.mockResolvedValue([]);
  useNetworkStore.setState({ yardHost: 'orchard.local', routes: [], status, steps: null, certificates: null, loaded: true, error: null, warning: null });
  useTailscaleStore.setState({ status: null });
  useHostStore.setState({ current: null });
  useAppsStore.setState({ list: null });
});
afterEach(() => {
  globalThis.__media = () => false;
});

describe('Routes rings', () => {
  it('shows the rings picture (200 px, 56 on a phone) and reads the apps for their colours', async () => {
    const { container, unmount } = render(<RoutesTab />);
    const box = container.querySelector('[aria-hidden="true"].h-\\[200px\\]');
    expect(box).not.toBeNull();
    expect(api.listApps).toHaveBeenCalled();
    await waitFor(() => expect(container.querySelector('canvas')).not.toBeNull());
    unmount();
    globalThis.__media = (q) => q.includes('max-width');
    const phone = render(<RoutesTab />);
    expect(phone.container.querySelector('[aria-hidden="true"].h-\\[56px\\]')).not.toBeNull();
  });
});

describe('Away tunnel', () => {
  it('shows the tunnel picture, open once Tailscale is connected', () => {
    useTailscaleStore.setState({ status: ts('Running') });
    const { rerender, container } = render(<AwayPage />);
    expect(screen.getByRole('heading', { name: 'Connected to your tailnet' })).toBeInTheDocument();
    expect(screen.getByText('Only this box is shared')).toBeInTheDocument();
    expect(container.querySelector('[aria-hidden="true"].w-\\[72px\\]')).not.toBeNull();
    useTailscaleStore.setState({ status: ts('NeedsLogin') });
    rerender(<AwayPage />);
    expect(screen.getByRole('heading', { name: 'Reach your apps from anywhere' })).toBeInTheDocument();
    expect(screen.queryByText('Only this box is shared')).toBeNull();
  });
});

describe('Domains gate', () => {
  it('loads the certificates and says when the soonest one ends', async () => {
    useNetworkStore.setState({ routes: [route('a.example.net', true), route('b.example.net', true)] });
    api.getCertificates.mockResolvedValue([cert('a.example.net', 60), cert('b.example.net', 20)]);
    render(<InternetPage />);
    expect(api.getCertificates).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.getByTestId('gate-words')).toHaveTextContent(/^Valid until \d{1,2} [A-Z][a-z]{2}/));
    const soon = new Date(Date.now() + 20 * DAY);
    expect(screen.getByTestId('gate-words').textContent).toContain(soon.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }));
  });

  it('says plainly when no route is public or a certificate is missing', async () => {
    const { unmount } = render(<InternetPage />);
    expect(screen.getByRole('heading', { name: 'Nothing is open to the internet' })).toBeInTheDocument();
    expect(screen.queryByTestId('gate-words')).toBeNull();
    unmount();
    useNetworkStore.setState({ routes: [route('a.example.net', true)], certificates: null });
    api.getCertificates.mockResolvedValue([{ domain: 'a.example.net', issuer: '', notBefore: '', notAfter: '' }]);
    render(<InternetPage />);
    await waitFor(() => expect(screen.getByTestId('gate-words')).toHaveTextContent('No certificate yet'));
  });

  it('says a certificate that ended', async () => {
    useNetworkStore.setState({ routes: [route('a.example.net', true)] });
    api.getCertificates.mockResolvedValue([cert('a.example.net', -2)]);
    render(<InternetPage />);
    await waitFor(() => expect(screen.getByTestId('gate-words')).toHaveTextContent(/^Expired on/));
  });
});

describe('ReachCard pictures', () => {
  it('puts a small picture at the start of each row and loads the certificates', async () => {
    const { container } = render(<ReachCard routes={[route('a.example.net', true)]} status={status} tailscale={ts('Running')} loaded error={null} />);
    expect(api.getCertificates).toHaveBeenCalledTimes(1);
    expect(container.querySelectorAll('li [aria-hidden="true"].w-\\[72px\\]')).toHaveLength(3);
    expect(screen.getByText('Tailscale connected')).toBeInTheDocument();
    await waitFor(() => expect(container.querySelectorAll('canvas')).toHaveLength(3));
  });
});
