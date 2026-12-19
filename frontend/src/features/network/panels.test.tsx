/**
 * @file panels.test.tsx
 * @description The Network side panels (gaps N1 to N6): a route opens in a side panel from its name or its row menu and is edited there, deleting a route asks for its name first and says the app keeps running, the Interfaces page opens an interface and a port in panels (the port linking to its app), and a tailnet device opens with its names and addresses.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useHostNetworkStore } from '@/stores/hostNetworkStore';
import { useNetworkStore } from '@/stores/networkStore';
import { useStageStore } from '@frameer/shell/stageStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { AwayPage } from './AwayPage';
import { ConnectionPage } from './ConnectionPage';
import { RoutesTab } from './RoutesTab';

const ROUTE: api.Route = {
  id: 'r1', host: 'vault.example.net', app: 'vaultwarden', target: 'vaultwarden:80', home: true, tailnet: false, public: false, forwardAuth: false, rateLimit: false,
  checklist: { appLogin: false, adminBlocked: false },
  homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: false, items: [] },
};

let slot: HTMLElement;

beforeEach(() => {
  vi.restoreAllMocks();
  document.body.innerHTML = '';
  slot = document.createElement('div');
  document.body.appendChild(slot);
  act(() => useStageStore.setState({ panelTarget: slot }));
  useNetworkStore.setState({ yardHost: 'orchard.local', routes: [ROUTE], status: null, steps: null, loaded: true, error: null, warning: null });
});

describe('Routes', () => {
  it('opens a route in the side panel from its name', () => {
    render(<RoutesTab />);
    fireEvent.click(screen.getByRole('button', { name: 'vault.example.net' }));
    const form = within(slot).getByRole('form', { name: 'Route vault.example.net' });
    expect(within(form).getByLabelText('Name')).toHaveValue('vault.example.net');
    expect(within(form).getByRole('button', { name: 'Delete route' })).toBeInTheDocument();
  });

  it('opens Yard’s own name read only, never public', () => {
    render(<RoutesTab />);
    fireEvent.click(screen.getByRole('button', { name: 'orchard.local' }));
    expect(within(slot).getByTestId('yard-route-panel')).toHaveTextContent('never public');
  });

  it('deletes a route from the row menu only after its name is typed', async () => {
    const remove = vi.spyOn(api, 'deleteRoute').mockResolvedValue({});
    vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
    vi.spyOn(api, 'getNetworkStatus').mockRejectedValue(new Error('no status'));
    render(<RoutesTab />);
    fireEvent.click(screen.getByRole('button', { name: 'vault.example.net actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete route…' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('vaultwarden keeps running');
    const go = within(dialog).getByRole('button', { name: 'Delete route' });
    expect(go).toBeDisabled();
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'vault.example.net' } });
    fireEvent.click(go);
    await waitFor(() => expect(remove).toHaveBeenCalledWith('r1'));
  });
});

describe('Connection', () => {
  it('opens an interface and a port in panels, the port linking to its app', async () => {
    useHostNetworkStore.setState({
      network: { readOnly: true, interfaces: [{ name: 'eno1', kind: 'ethernet', state: 'up', mac: '', mtu: 1500, speedMbps: 1000, addresses: ['192.168.1.20/24'], default: true, config: null }, { name: 'wlp2s0', kind: 'wifi', state: 'down', mac: '52:54:00:12:34:56', mtu: 1500, speedMbps: 0, addresses: [], default: false, config: null }], dns: [], dnsSource: '', defaultRoutes: [] },
      ports: [{ protocol: 'tcp', address: '0.0.0.0', port: 2283, public: true, process: 'docker-proxy', container: 'immich-1', app: 'immich' }],
      error: null,
    });
    vi.spyOn(api, 'getHostNetwork').mockResolvedValue(useHostNetworkStore.getState().network as api.HostNetwork);
    vi.spyOn(api, 'listPorts').mockResolvedValue(useHostNetworkStore.getState().ports as api.ListeningPort[]);
    render(<ConnectionPage />);
    fireEvent.click(await screen.findByRole('button', { name: /wlp2s0/ }));
    expect(within(slot).getByTestId('nic-panel')).toHaveTextContent('52:54:00:12:34:56');
    fireEvent.click(screen.getByRole('button', { name: 'Open port 2283' }));
    const port = await within(slot).findByTestId('port-panel');
    expect(within(port).getByRole('link', { name: 'Open immich' })).toHaveAttribute('href', '/apps/immich');
  });
});

describe('Away from home', () => {
  it('opens a tailnet device with its names and addresses', () => {
    useTailscaleStore.setState({
      status: {
        installed: true, state: 'Running', authURL: '', tailnet: 'orchard.ts.net', name: 'orchard', https: false, certReady: false,
        devices: [{ name: 'phone', dnsName: 'phone.orchard.ts.net', os: 'iOS', ips: ['100.64.0.2'], online: false, lastSeen: '2026-10-28T10:00:00Z', self: false }],
      } as api.TailscaleStatus,
    });
    vi.spyOn(api, 'getTailscale').mockResolvedValue(useTailscaleStore.getState().status as api.TailscaleStatus);
    render(<AwayPage />);
    fireEvent.click(screen.getByRole('button', { name: /phone/ }));
    const panel = within(slot).getByTestId('device-panel');
    expect(panel).toHaveTextContent('phone.orchard.ts.net');
    expect(panel).toHaveTextContent('100.64.0.2');
  });
});
