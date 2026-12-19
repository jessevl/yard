/**
 * @file ReachSection.test.tsx
 * @description "Reachable at" and plain HTTP at home: the switch shows only for a .local route without Yard's sign-in, sends the whole route back with homeHttp on, and once on shows the http:// address and what plain HTTP costs.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, AppRoute, Route } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { ReachSection } from './AppPanelSections';

const api = vi.hoisted(() => ({ listRoutes: vi.fn(), updateRoute: vi.fn(), listAppRoutes: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));

const app = { slug: 'drift', name: 'Drift', webPort: 8090, containers: [] } as unknown as App;

function route(patch: Partial<Route> = {}): Route {
  return {
    id: 'r1', host: 'drift.local', app: 'drift', target: 'drift-drift-1:8090', home: true, tailnet: false, public: false,
    forwardAuth: false, rateLimit: false, checklist: { appLogin: false, adminBlocked: false }, homeHttp: false, keyedDoors: false, problem: '',
    publicChecklist: { ready: false, items: [] }, ...patch,
  };
}

const show = (r: Route) => useUpdatesStore.setState({ routes: { drift: [r as AppRoute] } });

beforeEach(() => {
  vi.clearAllMocks();
});

describe('plain HTTP at home', () => {
  it('turns it on for the .local route and then shows the http address and the warning', async () => {
    show(route());
    api.listRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [route()] });
    api.updateRoute.mockResolvedValue({ route: route({ homeHttp: true }) });
    api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [route({ homeHttp: true })] });
    render(<ReachSection app={app} />);
    const toggle = screen.getByRole('switch', { name: 'Also over plain HTTP at home' });
    expect(toggle).toHaveAttribute('aria-checked', 'false');
    expect(screen.queryByText(/anyone on your home network can read/)).toBeNull();
    fireEvent.click(toggle);
    await waitFor(() => expect(api.updateRoute).toHaveBeenCalledWith('r1', expect.objectContaining({ host: 'drift.local', home: true, homeHttp: true })));
    expect(await screen.findByRole('link', { name: 'http://drift.local' })).toHaveAttribute('href', 'http://drift.local');
    expect(screen.getByText(/anyone on your home network can read/)).toBeInTheDocument();
  });

  it('is not offered behind Yard’s sign-in or for a name that is not .local', () => {
    show(route({ forwardAuth: true }));
    const { unmount } = render(<ReachSection app={app} />);
    expect(screen.queryByRole('switch', { name: 'Also over plain HTTP at home' })).toBeNull();
    unmount();
    show(route({ host: 'drift.example.net' }));
    render(<ReachSection app={app} />);
    expect(screen.queryByRole('switch', { name: 'Also over plain HTTP at home' })).toBeNull();
  });

  it('keeps homeHttp when another way is switched', async () => {
    show(route({ homeHttp: true }));
    api.listRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [route({ homeHttp: true })] });
    api.updateRoute.mockResolvedValue({ route: route({ homeHttp: true, tailnet: true }) });
    api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [route({ homeHttp: true, tailnet: true })] });
    render(<ReachSection app={app} />);
    fireEvent.click(screen.getByRole('switch', { name: 'Reachable through Tailscale' }));
    await waitFor(() => expect(api.updateRoute).toHaveBeenCalledWith('r1', expect.objectContaining({ tailnet: true, homeHttp: true })));
  });
});

describe('with a home domain set', () => {
  it('does not offer plain HTTP at home', () => {
    show(route());
    useNetworkStore.setState({ loaded: true, status: { hideHomeHttp: true, hideCATrust: true, homeDomain: 'home.example.com' } as never });
    render(<ReachSection app={app} />);
    expect(screen.queryByRole('switch', { name: 'Also over plain HTTP at home' })).toBeNull();
    useNetworkStore.setState({ status: null, loaded: false });
  });
});

describe('the .local name beside the home domain name', () => {
  const named = () => {
    const r = route({ domainHost: 'drift.home.example.com' } as Partial<Route>);
    show(r);
    api.listRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [r] });
  };

  it('shows both names while .local names are announced', () => {
    named();
    useNetworkStore.setState({ loaded: true, status: { localNames: true, homeDomain: 'home.example.com' } as never });
    render(<ReachSection app={app} />);
    expect(screen.getByText('drift.home.example.com')).toBeInTheDocument();
    expect(screen.getByText('drift.local')).toBeInTheDocument();
  });

  it('shows only the home domain name while they are off', () => {
    named();
    useNetworkStore.setState({ loaded: true, status: { localNames: false, homeDomain: 'home.example.com' } as never });
    render(<ReachSection app={app} />);
    expect(screen.getByText('drift.home.example.com')).toBeInTheDocument();
    expect(screen.queryByText('drift.local')).toBeNull();
  });
});
