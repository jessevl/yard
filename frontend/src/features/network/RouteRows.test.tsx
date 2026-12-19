/**
 * @file RouteRows.test.tsx
 * @description The route rows: chips, where a route goes and its problem as words; the lock saves at once with the rest of the route as it was (suite apps and Yard are always locked); the globe opens the sheet (the app's own login is confirmed for an app outside the suite) and closing asks first; Yard's own globe never works; a .local route shows its public twin on its own row.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useNetworkStore } from '@/stores/networkStore';
import { RouteRows } from './RouteRows';
import { goesTo, routeInitials } from './routeText';
import { listed } from './routeTwins';

const ROUTE: api.Route = {
  id: 'r1', host: 'books.example.net', app: 'lighthouse', target: 'lighthouse:8083', home: true, tailnet: true, public: false, forwardAuth: true, rateLimit: true,
  checklist: { appLogin: false, adminBlocked: false }, homeHttp: false, keyedDoors: false, problem: 'Lighthouse is not answering on port 8083.', publicChecklist: { ready: false, items: [] },
};
const LOCAL: api.Route = { ...ROUTE, id: 'r2', host: 'photos.local', app: 'immich', target: 'immich:2283', forwardAuth: false, rateLimit: false, homeHttp: true, problem: '' };
const JELLY: api.Route = { ...ROUTE, id: 'r4', host: 'jelly.example.net', app: 'jellyfin', target: 'jellyfin:8096', forwardAuth: false, problem: '' };
const SUITE: api.Route = { ...LOCAL, id: 'r3', host: 'drift.local', app: 'drift', target: 'drift:8080', forwardAuth: true, homeHttp: false };

function rows(routes: api.Route[] = [ROUTE, LOCAL]) {
  const onOpen = vi.fn();
  render(<RouteRows routes={routes} yardHost="orchard.local" openId={null} onOpen={onOpen} onDelete={vi.fn()} openPorts={{ immich: 2283 }} />);
  return onOpen;
}

beforeEach(() => {
  vi.restoreAllMocks();
  useNetworkStore.setState({ routes: [], steps: null, loaded: true });
  useAuthStore.setState({ me: { id: 'u1', owner: true } as never });
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
  vi.spyOn(api, 'getNetworkStatus').mockRejectedValue(new Error('no status'));
  vi.spyOn(api, 'getPublicSteps').mockResolvedValue({ lanAddresses: ['192.168.1.5'], ports: [443], dns01: true, steps: [] });
});

describe('route words', () => {
  it('says where a route goes and gives letters for its icon', () => {
    expect(goesTo(ROUTE)).toBe('Lighthouse · port 8083');
    expect(goesTo({ app: '', target: 'host:9' })).toBe('host · port 9');
    expect(routeInitials(ROUTE)).toBe('Li');
  });
});

describe('RouteRows', () => {
  it('shows chips, where it goes and the problem under the route', () => {
    rows();
    const row = screen.getByTestId('route-books.example.net');
    expect(row).toHaveTextContent('Lighthouse · port 8083');
    expect(row).toHaveTextContent('Lighthouse is not answering on port 8083.');
    const local = screen.getByTestId('route-photos.local');
    expect(local).toHaveTextContent('Anyone on your network');
    expect(local).toHaveTextContent('Also open directly on port 2283, without HTTPS.');
    expect(local).toHaveTextContent('Plain HTTP at home');
  });

  it('keeps Yard itself locked and never on the internet', () => {
    rows();
    const row = screen.getByTestId('route-yard');
    expect(within(row).getByRole('button', { name: /always signs in with Yard/ })).toBeDisabled();
    expect(within(row).getByRole('button', { name: 'orchard.local is never on the internet' })).toBeDisabled();
  });

  it('has no switches: every route answers at home and on the tailnet', () => {
    rows();
    expect(screen.queryByRole('switch')).toBeNull();
  });

  it('saves the lock at once with the rest of the route as it was', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: LOCAL });
    rows();
    fireEvent.click(within(screen.getByTestId('route-photos.local')).getByRole('button', { name: /open to anyone on your network/ }));
    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(update).toHaveBeenCalledWith('r2', expect.objectContaining({ forwardAuth: true, home: true, tailnet: true, homeHttp: false }));
  });

  it('cannot take the lock off a suite app', () => {
    rows([SUITE]);
    expect(within(screen.getByTestId('route-drift.local')).getByRole('button', { name: /always signs in with Yard/ })).toBeDisabled();
  });

  it('opens the sheet from the globe; an app outside the suite can take the app’s own login, confirmed, and loses Yard sign-in', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: ROUTE });
    rows([JELLY]);
    fireEvent.click(screen.getByRole('button', { name: 'Open jelly.example.net to the internet' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByLabelText('Public name')).toHaveValue('jelly.example.net');
    expect(dialog).toHaveTextContent('Yard sign-in (people you choose)');
    fireEvent.click(within(dialog).getByRole('radio', { name: /The app’s own login/ }));
    const open = within(dialog).getByRole('button', { name: 'Open to the internet' });
    expect(open).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Jellyfin has its own login' }));
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Its admin pages are blocked' }));
    fireEvent.click(open);
    await waitFor(() => expect(update).toHaveBeenCalledWith('r4', expect.objectContaining({ public: true, forwardAuth: false, checklist: { appLogin: true, adminBlocked: true } })));
  });

  it('offers Yard sign-in for an app outside the suite behind the gate, turning it on in place when it is off', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: ROUTE });
    useNetworkStore.setState({ gate: { enabled: false, host: 'signin.example.net', url: '', paths: [], publicRoutes: [] } });
    rows([JELLY]);
    fireEvent.click(screen.getByRole('button', { name: 'Open jelly.example.net to the internet' }));
    let dialog = await screen.findByRole('dialog');
    // Recommended and chosen: it needs the gate, which can be turned on here.
    expect(within(dialog).getByRole('radio', { name: /Yard sign-in/ })).toHaveAttribute('aria-checked', 'true');
    expect(within(dialog).getByRole('button', { name: 'Turn on' })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Open to the internet' })).toBeDisabled();
    act(() => useNetworkStore.setState({ gate: { enabled: true, host: 'signin.example.net', url: 'https://signin.example.net', paths: [], publicRoutes: [] } }));
    dialog = await screen.findByRole('dialog');
    expect(within(dialog).queryByRole('button', { name: 'Turn on' })).toBeNull();
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Its admin pages are blocked' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Open to the internet' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r4', expect.objectContaining({ public: true, forwardAuth: true, checklist: { appLogin: true, adminBlocked: true } })));
  });

  it('the lock of a public app outside the suite asks to turn the gate on, then puts Yard sign-in in front', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: ROUTE });
    useNetworkStore.setState({ gate: { enabled: false, host: 'signin.example.net', url: '', paths: [], publicRoutes: [] } });
    rows([{ ...JELLY, public: true, checklist: { appLogin: true, adminBlocked: true } }]);
    fireEvent.click(within(screen.getByTestId('route-jelly.example.net')).getByTestId('lock-button'));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Turn on Sign in from the internet?');
    expect(update).not.toHaveBeenCalled();
    act(() => useNetworkStore.setState({ gate: { enabled: true, host: 'signin.example.net', url: 'https://signin.example.net', paths: [], publicRoutes: [] } }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r4', expect.objectContaining({ public: true, forwardAuth: true })));
  });

  it('sends a suite app through Sign in from the internet, which the sheet offers to turn on', async () => {
    useNetworkStore.setState({ gate: { enabled: false, host: 'signin.example.net', url: '', paths: [], publicRoutes: [] } });
    rows([SUITE]);
    fireEvent.click(screen.getByRole('button', { name: 'Open drift.local to the internet' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('People who sign in to Yard');
    expect(within(dialog).queryByRole('switch')).toBeNull();
    expect(within(dialog).getByRole('button', { name: 'Open to the internet' })).toBeDisabled();
  });

  it('saves a .local route’s public name as a route of its own, keeping the .local route', async () => {
    const create = vi.spyOn(api, 'createRoute').mockResolvedValue({ route: { ...LOCAL, host: 'photos.example.net', public: true } });
    rows([LOCAL]);
    fireEvent.click(screen.getByRole('button', { name: 'Open photos.local to the internet' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Public name'), { target: { value: 'photos.example.net' } });
    fireEvent.click(within(dialog).getByRole('radio', { name: /The app’s own login/ }));
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Immich has its own login' }));
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Its admin pages are blocked' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Open to the internet' }));
    await waitFor(() => expect(create).toHaveBeenCalledWith(expect.objectContaining({ host: 'photos.example.net', target: 'immich:2283', public: true, forwardAuth: false, home: true, tailnet: true })));
  });

  it('refuses a name under the home domain or a .local name in the sheet', async () => {
    rows([LOCAL]);
    fireEvent.click(screen.getByRole('button', { name: 'Open photos.local to the internet' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Public name'), { target: { value: 'photos.local' } });
    expect(dialog).toHaveTextContent('A .local name only works at home');
    expect(within(dialog).getByRole('button', { name: 'Open to the internet' })).toBeDisabled();
  });

  it('shows a public twin on its .local route’s row, and closing it asks first', async () => {
    const twin: api.Route = { ...LOCAL, id: 'r9', host: 'photos.example.net', public: true, forwardAuth: false, homeHttp: false };
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: twin });
    rows([LOCAL, twin]);
    expect(screen.queryByTestId('route-photos.example.net')).toBeNull();
    const row = screen.getByTestId('route-photos.local');
    expect(row).toHaveTextContent('photos.example.net');
    expect(row).toHaveTextContent('On the internet');
    expect(row).toHaveTextContent('App’s own login');
    fireEvent.click(within(row).getByRole('button', { name: /is on the internet/ }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close it' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r9', expect.objectContaining({ public: false })));
    expect(listed([LOCAL, twin])).toEqual([LOCAL]);
  });

  it('opens a route from its name', () => {
    const onOpen = rows();
    fireEvent.click(screen.getByRole('button', { name: 'books.example.net' }));
    expect(onOpen).toHaveBeenCalledWith('r1');
  });
});
