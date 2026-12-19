/**
 * @file LocalNamesCard.test.tsx
 * @description The .local names card: no switch without a home domain, the switch with one, a confirmation before turning them off (the .local names stop working), the words and the missing "Trust on a device" while they are off, turning them back on at once, a refusal shown in words, and the .local twin leaving the route row, the route editor and the app panel's names.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { RouteEditor } from './RouteEditor';
import { RouteRows } from './RouteRows';
import { LocalNames } from './LocalNamesCard';

const STATUS = { proxyRunning: true, yardHost: 'orchard.local', names: ['orchard.local', 'photos.local'], localNames: true, hideCATrust: true, hideHomeHttp: true, homeDomain: 'home.example.com' } as api.NetworkStatus;
const OFF = { ...STATUS, names: [], localNames: false } as api.NetworkStatus;
const ROUTE: api.Route = {
  id: 'r2', host: 'photos.local', app: 'immich', target: 'immich:2283', home: true, tailnet: false, public: false, forwardAuth: false, rateLimit: false,
  checklist: { appLogin: false, adminBlocked: false }, homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: false, items: [] },
};

function setDomain(on: boolean) {
  useHomeDomainStore.setState({
    status: on ? ({ configured: true, domain: 'home.example.com', apps: [{ app: 'yard', host: 'orchard.home.example.com' }], appsPending: [] } as unknown as api.HomeDomainStatus) : ({ configured: false, domain: '', apps: [], appsPending: [] } as unknown as api.HomeDomainStatus),
    providers: [], error: null, warning: null,
  });
}

beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(api, 'getHomeDomain').mockImplementation(async () => useHomeDomainStore.getState().status as api.HomeDomainStatus);
  vi.spyOn(api, 'getCaInfo').mockRejectedValue(new Error('not ready'));
  vi.spyOn(api, 'getNetworkStatus').mockImplementation(async () => useNetworkStore.getState().status as api.NetworkStatus);
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [ROUTE] });
  useNetworkStore.setState({ yardHost: 'orchard.local', routes: [ROUTE], loaded: true, status: STATUS });
  setDomain(true);
});

describe('LocalNames card', () => {
  it('has a switch for counting this network\'s IPv6 addresses as home, on by default, saved at once', async () => {
    setDomain(false);
    const save = vi.spyOn(api, 'saveIPv6Home').mockResolvedValue({ status: { ...STATUS, ipv6Home: false } as api.NetworkStatus });
    render(<LocalNames withDomain={false} />);
    const toggle = screen.getByRole('switch', { name: /IPv6 addresses as home/ });
    expect(toggle).toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() => expect(save).toHaveBeenCalledWith(false));
    await waitFor(() => expect(screen.getByRole('switch', { name: /IPv6 addresses as home/ })).not.toBeChecked());
  });

  it('has no .local names switch without a home domain', () => {
    setDomain(false);
    useNetworkStore.setState({ status: { ...STATUS, homeDomain: '' } });
    render(<LocalNames withDomain={false} />);
    expect(screen.queryByRole('switch', { name: /.local names/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Trust on a device' })).toBeInTheDocument();
  });

  it('has the switch on with a home domain, and asks before turning the names off', async () => {
    const save = vi.spyOn(api, 'saveLocalNames').mockImplementation(async () => {
      useNetworkStore.setState({ status: OFF });
      return { status: OFF };
    });
    render(<LocalNames withDomain />);
    const toggle = screen.getByRole('switch', { name: 'Announce .local names' });
    expect(toggle).toHaveAttribute('aria-checked', 'true');
    fireEvent.click(toggle);
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('The .local names stop working on your home network');
    expect(dialog).toHaveTextContent('during an outage your apps may not open by name');
    expect(save).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Turn off .local names' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith(false));
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Announce .local names' })).toHaveAttribute('aria-checked', 'false'));
    expect(screen.getByTestId('local-names-row')).toHaveTextContent('Yard does not announce .local names for your apps. Open them at their <name>.home.example.com addresses.');
    expect(screen.queryByRole('button', { name: 'Trust on a device' })).toBeNull();
    // "Without internet" would promise what the card no longer gives.
    expect(screen.getByRole('heading', { name: 'Local names' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Without internet' })).toBeNull();
  });

  it('turns the names back on without asking', async () => {
    useNetworkStore.setState({ status: OFF });
    const save = vi.spyOn(api, 'saveLocalNames').mockImplementation(async () => {
      useNetworkStore.setState({ status: STATUS });
      return { status: STATUS };
    });
    render(<LocalNames withDomain />);
    fireEvent.click(screen.getByRole('switch', { name: 'Announce .local names' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(save).toHaveBeenCalledWith(true));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Trust on a device' })).toBeInTheDocument());
  });

  it('says in words why Yard refused', async () => {
    vi.spyOn(api, 'saveLocalNames').mockRejectedValue(new ClientResponseError({ status: 400, response: { message: 'Set a home domain first.' } }));
    render(<LocalNames withDomain />);
    fireEvent.click(screen.getByRole('switch', { name: 'Announce .local names' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Turn off .local names' }));
    await waitFor(() => expect(screen.getByRole('dialog')).toHaveTextContent('Set a home domain first.'));
    expect(screen.getByRole('switch', { name: 'Announce .local names' })).toHaveAttribute('aria-checked', 'true');
  });
});

describe('the .local twin while the names are off', () => {
  const rows = () => render(<RouteRows routes={[ROUTE]} yardHost="orchard.local" openId={null} onOpen={vi.fn()} onDelete={vi.fn()} />);

  it('shows the .local name under the home name while they are on', () => {
    rows();
    expect(within(screen.getByTestId('route-photos.local')).getByTestId('local-name')).toHaveTextContent('photos.local');
    expect(within(screen.getByTestId('route-yard')).getByTestId('local-name')).toHaveTextContent('orchard.local');
  });

  it('shows only the home domain name in the rows', () => {
    useNetworkStore.setState({ status: OFF });
    rows();
    const row = screen.getByTestId('route-photos.local');
    expect(row).toHaveTextContent('photos.home.example.com');
    expect(screen.queryByTestId('local-name')).toBeNull();
  });

  it('shows only the home domain name in the route editor', () => {
    useNetworkStore.setState({ status: OFF });
    render(<RouteEditor route={ROUTE} onClose={vi.fn()} />);
    const list = screen.getByRole('list', { name: 'Addresses' });
    expect(list).toHaveTextContent('photos.home.example.com');
    expect(list).not.toHaveTextContent('home, also offline');
  });
});
