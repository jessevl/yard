/**
 * @file RouteEditor.test.tsx
 * @description The route editor: no switches for home or tailnet, "Who can open it" as two options (a new route has the lock on; a suite app is always locked; a public app outside the suite can have either, Yard sign-in through the gate), the internet as one switch that opens the sheet (not for a route that is not saved yet), and what is saved is what the server is sent; a refusal from the server is shown as it came.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { AppList } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useNetworkStore } from '@/stores/networkStore';
import { RouteEditor } from './RouteEditor';

const SAVED: api.Route = {
  id: 'r1',
  host: 'vault.example.net',
  app: 'vaultwarden',
  target: 'vaultwarden:80',
  home: true,
  tailnet: false,
  public: false,
  forwardAuth: false,
  rateLimit: false,
  checklist: { appLogin: false, adminBlocked: false },
  homeHttp: false,
  keyedDoors: false,
  problem: '',
  publicChecklist: { ready: false, items: [] },
};

function stubReload() {
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
  vi.spyOn(api, 'getNetworkStatus').mockRejectedValue(new Error('no status'));
}

beforeEach(() => {
  vi.restoreAllMocks();
  useAppsStore.setState({ list: null });
  useNetworkStore.setState({ routes: [], steps: { lanAddresses: ['192.168.1.5'], ports: [80, 443], steps: ['Give this box a fixed address.', 'Forward TCP 80 and 443 to it.'] }, loaded: true });
});

describe('RouteEditor', () => {
  it('saves a new route with the lock on and what was typed', async () => {
    const create = vi.spyOn(api, 'createRoute').mockResolvedValue({ route: { ...SAVED, host: 'photos.local' } });
    stubReload();
    const onClose = vi.fn();
    render(<RouteEditor route={null} onClose={onClose} />);
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('radio', { name: /People signed in to Yard/ })).toBeChecked();
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Photos.local' } });
    fireEvent.change(screen.getByLabelText('Container and port'), { target: { value: 'immich-server:2283' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ host: 'photos.local', target: 'immich-server:2283', home: true, tailnet: true, public: false, forwardAuth: true }));
  });

  it('has no switches for home or tailnet', () => {
    render(<RouteEditor route={SAVED} onClose={vi.fn()} />);
    expect(screen.queryByRole('switch', { name: /at home|tailnet/i })).toBeNull();
    expect(screen.getAllByRole('switch').map((el) => el.getAttribute('aria-checked'))).toEqual(['false']);
  });

  it('chooses who can open it', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: SAVED });
    stubReload();
    render(<RouteEditor route={{ ...SAVED, forwardAuth: true }} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('radio', { name: /Anyone on your network and tailnet/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r1', expect.objectContaining({ forwardAuth: false })));
  });

  it('needs the route saved before it can go on the internet, then opens the sheet', async () => {
    const { unmount } = render(<RouteEditor route={null} onClose={vi.fn()} />);
    expect(screen.getByRole('switch', { name: 'On the internet' })).toBeDisabled();
    unmount();
    vi.spyOn(api, 'getPublicSteps').mockResolvedValue({ lanAddresses: ['192.168.1.5'], ports: [443], dns01: true, steps: [] });
    render(<RouteEditor route={SAVED} onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('switch', { name: 'On the internet' }));
    expect(await screen.findByRole('dialog', { name: /to the internet/ })).toBeInTheDocument();
  });

  it('turns a public route off with Save, and puts the lock back on', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: SAVED });
    stubReload();
    const onClose = vi.fn();
    render(<RouteEditor route={{ ...SAVED, public: true, checklist: { appLogin: true, adminBlocked: true } }} onClose={onClose} />);
    expect(screen.getByRole('radio', { name: /People signed in to Yard/ })).toBeEnabled();
    fireEvent.click(screen.getByRole('switch', { name: 'On the internet' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(update).toHaveBeenCalledWith('r1', expect.objectContaining({ public: false, forwardAuth: true }));
  });

  it('shows the refusal of the server as it came', async () => {
    vi.spyOn(api, 'createRoute').mockRejectedValue(new ClientResponseError({ status: 409, response: { message: 'Another device on your network answers photos.local.' } }));
    render(<RouteEditor route={null} onClose={vi.fn()} />);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'photos.local' } });
    fireEvent.change(screen.getByLabelText('Container and port'), { target: { value: 'a:1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Another device on your network answers photos.local.');
  });
});

describe('RouteEditor Goes to', () => {
  it('chooses an app and one of its ports', async () => {
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: SAVED });
    stubReload();
    const container = { name: 'sonarr', ports: [{ private: 8989, public: 8989, proto: 'tcp' }, { private: 9898, proto: 'tcp' }] };
    useAppsStore.setState({ list: { apps: [{ slug: 'sonarr', name: 'Sonarr', webPort: 8989, containers: [container] }] } as unknown as AppList });
    render(<RouteEditor route={SAVED} onClose={vi.fn()} />);
    fireEvent.change(screen.getByRole('combobox', { name: 'App' }), { target: { value: 'sonarr' } });
    expect(screen.getByRole('button', { name: 'Sonarr · 8989 (web)' })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(screen.getByRole('button', { name: 'Sonarr · 9898' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r1', expect.objectContaining({ app: 'sonarr', target: 'sonarr:9898' })));
  });
});

describe('RouteEditor and the gate', () => {
  const suite = { ...SAVED, host: 'mail.example.net', app: 'harbour', target: 'harbour:8070' };
  const gate = (enabled: boolean): api.GateSettings => ({ enabled, host: 'signin.example.net', url: enabled ? 'https://signin.example.net' : '', paths: [], publicRoutes: [] });

  it('keeps a suite app always behind Yard sign-in', () => {
    useNetworkStore.setState({ gate: gate(true) });
    render(<RouteEditor route={{ ...suite, public: true }} onClose={vi.fn()} />);
    expect(screen.getByRole('radio', { name: /People signed in to Yard/ })).toBeChecked();
    expect(screen.getByRole('radio', { name: /People signed in to Yard/ })).toBeDisabled();
    expect(screen.getByRole('radio', { name: /Anyone on your network/ })).toBeDisabled();
  });

  it('offers keyed doors for a suite app only, off by default, and sends the switch', async () => {
    useNetworkStore.setState({ gate: gate(true) });
    const update = vi.spyOn(api, 'updateRoute').mockResolvedValue({ route: suite });
    stubReload();
    const { unmount } = render(<RouteEditor route={suite} onClose={vi.fn()} />);
    const doors = screen.getByRole('switch', { name: 'Let share links, sync and Cast through' });
    expect(doors).not.toBeChecked();
    fireEvent.click(doors);
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('r1', expect.objectContaining({ keyedDoors: true })));
    unmount();
    render(<RouteEditor route={SAVED} onClose={vi.fn()} />);
    expect(screen.queryByRole('switch', { name: 'Let share links, sync and Cast through' })).toBeNull();
  });
});
