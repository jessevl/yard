/**
 * @file ReachCard.test.tsx
 * @description The "Reaching your apps" card shows names, Tailscale and public routes from the APIs, and its loading and error states.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { NetworkStatus, Route, TailscaleStatus } from '@/api';
import { ReachCard } from './ReachCard';
import { reachRows } from './reachRows';

const status = (extra: Partial<NetworkStatus> = {}): NetworkStatus => ({ proxyRunning: true, error: '', applied: '', yardHost: 'orchard.local', names: ['orchard.local', 'photos.local'], namesSetup: { state: 'ready', error: '', job: '' }, acme: { directory: '', default: true, email: '' }, problems: {}, ...extra });
const ts = (extra: Partial<TailscaleStatus> = {}): TailscaleStatus => ({ installed: true, state: 'Running', authURL: '', tailnet: 't', name: 'orchard.tail1.ts.net', https: true, certReady: true, devices: [], ...extra });
const route = (host: string, pub: boolean) => ({ id: host, host, public: pub }) as Route;

describe('reachRows', () => {
  it('summarises names, a connected tailnet and public routes', () => {
    const rows = reachRows([route('vault.example.net', true), route('a.local', false)], status(), ts());
    expect(rows[0]).toMatchObject({ value: '2 names', detail: 'orchard.local · photos.local' });
    expect(rows[1]).toMatchObject({ value: 'Tailscale connected', detail: 'orchard.tail1.ts.net' });
    expect(rows[2]).toMatchObject({ value: 'Through your router · 1 app', detail: 'vault.example.net' });
  });
  it('says plainly when nothing is set up', () => {
    const rows = reachRows([], status({ names: [] }), ts({ installed: false, state: 'NotInstalled' }));
    expect(rows.map((r) => r.value)).toEqual(['No names yet', 'Not set up', 'None']);
  });
  it('reports a stopped proxy', () => {
    expect(reachRows([], status({ proxyRunning: false, error: 'caddy down' }), null)[0]).toMatchObject({ value: 'Proxy not running', detail: 'caddy down' });
  });
});

describe('ReachCard', () => {
  it('shows loading and error states', () => {
    const { rerender } = render(<ReachCard routes={[]} status={null} tailscale={null} loaded={false} error={null} />);
    expect(screen.getByText('Reading the network…')).toBeInTheDocument();
    rerender(<ReachCard routes={[]} status={null} tailscale={null} loaded error="Yard could not read its routes." />);
    expect(screen.getByText('Yard could not read its routes.')).toBeInTheDocument();
  });
});
