/**
 * @file AwayPage.test.tsx
 * @description Away from home: three stations while not set up (install, sign in, share this box) with the next action, and once connected "Only this box is shared" with the devices and the one line on who in the tailnet can reach what. No route has a Tailnet switch here or anywhere.
 */
import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { HomeDomainStatus, TailscaleStatus } from '@/api';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { AwayPage } from './AwayPage';
import { awayStations } from './awayModel';

const api = vi.hoisted(() => ({
  getTailscale: vi.fn(() => new Promise(() => undefined)),
  getHomeDomain: vi.fn(() => new Promise(() => undefined)),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const ts = (patch: Partial<TailscaleStatus> = {}): TailscaleStatus => ({ installed: true, state: 'Running', authURL: '', tailnet: 'me.github', name: 'orchard.ts.net', https: true, certReady: true, devices: [], ...patch });
const device = (name: string, os: string, online: boolean, self = false) => ({ name, dnsName: `${name}.ts.net`, os, ips: ['100.64.0.2'], online, lastSeen: '', self });
const HOME = { configured: true, domain: 'home.example.com', tailscale: { running: true, route: '192.168.1.5/32', advertised: true, approved: true, adminUrl: '', error: '' } } as HomeDomainStatus;

beforeEach(() => {
  vi.clearAllMocks();
  useTailscaleStore.setState({ status: null });
  useHomeDomainStore.setState({ status: null });
});

describe('Away from home, not set up', () => {
  it('shows install, sign in and share this box, with install as the next step', () => {
    useTailscaleStore.setState({ status: ts({ installed: false, state: 'NotInstalled' }) });
    render(<AwayPage />);
    const stations = screen.getByRole('list', { name: 'Steps' });
    expect(within(stations).getAllByRole('listitem').map((li) => li.getAttribute('data-state'))).toEqual(['idle', 'idle', 'idle']);
    expect(screen.getByRole('button', { name: 'Install Tailscale' })).toBeInTheDocument();
  });

  it('moves on to sign in once installed, and names the domain when one is set', () => {
    useTailscaleStore.setState({ status: ts({ state: 'NeedsLogin' }) });
    useHomeDomainStore.setState({ status: HOME });
    render(<AwayPage />);
    expect(screen.getByRole('heading', { name: 'Use home.example.com anywhere' })).toBeInTheDocument();
    expect(within(screen.getByRole('list', { name: 'Steps' })).getAllByRole('listitem').map((li) => li.getAttribute('data-state'))).toEqual(['done', 'you', 'idle']);
    expect(screen.getByRole('button', { name: 'Sign in to Tailscale' })).toBeInTheDocument();
  });
});

describe('Away from home, set up', () => {
  it('says only this box is shared and who can reach what', () => {
    useTailscaleStore.setState({ status: ts({ devices: [device('orchard', 'linux', true, true), device('phone', 'iOS', true), device('laptop', 'linux', false)] }) });
    useHomeDomainStore.setState({ status: HOME });
    render(<AwayPage />);
    expect(screen.getByRole('heading', { name: 'home.example.com works away' })).toBeInTheDocument();
    expect(screen.getByText('Only this box is shared')).toBeInTheDocument();
    expect(screen.getByText('2 of 3 devices online · tailnet me.github')).toBeInTheDocument();
    expect(screen.getByText(/Every device in your tailnet can reach your routes/)).toBeInTheDocument();
    // The one-time hint is for another Linux device, not for this box.
    expect(screen.getAllByText('tailscale set --accept-routes')).toHaveLength(1);
    fireEvent.click(screen.getByText('Details'));
    expect(screen.getByText(/certificate in place/)).toBeInTheDocument();
  });

  it('asks before signing out', () => {
    useTailscaleStore.setState({ status: ts() });
    render(<AwayPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Tailscale actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Sign out of Tailscale…' }));
    expect(screen.getByRole('alertdialog')).toHaveTextContent('will no longer reach this box');
  });
});

describe('awayStations', () => {
  it('turns the share station into the person’s turn until the route is approved', () => {
    const waiting = { ...HOME, tailscale: { ...HOME.tailscale, approved: false } } as HomeDomainStatus;
    expect(awayStations(ts(), waiting).map((s) => s.state)).toEqual(['done', 'done', 'you']);
    expect(awayStations(ts(), HOME).map((s) => s.state)).toEqual(['done', 'done', 'done']);
    expect(awayStations(ts(), null).map((s) => s.state)).toEqual(['done', 'done', 'idle']);
  });
});
