/**
 * @file hostPages.test.tsx
 * @description The Host pages against a mocked API: hardware, services (Docker asks first and sends the confirmation), the journal (filters sent as typed, older entries, follow), power (the server's name typed before restart, the schedule), time and language (each part saves on its own), Yard's own update (token when the repository is private, update behind a confirmation, the page coping with Yard going away), and the read-only Connection page.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { HostPower, HostService, HostSystem, YardStatus } from '@/api';
import { ConnectionPage } from '@/features/network/ConnectionPage';
import { useHostNetworkStore } from '@/stores/hostNetworkStore';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { HardwarePage } from './HardwarePage';
import { HostLogsPage } from './HostLogsPage';
import { PowerPage } from './PowerPage';
import { ServicesPage } from './ServicesPage';
import { TimePage } from './TimePage';
import { YardTile } from './YardTile';

const api = vi.hoisted(() => ({
  getGraphics: vi.fn(() => Promise.resolve({ state: 'none', message: '', card: null, driver: { running: '', installed: '' }, toolkit: false, canSetUp: false, job: null })),
  getHostSystem: vi.fn(),
  saveHostSystem: vi.fn(),
  getHostHardware: vi.fn(),
  listHostServices: vi.fn(),
  restartHostService: vi.fn(),
  getJournal: vi.fn(),
  followJournal: vi.fn(() => () => undefined),
  getHostPower: vi.fn(),
  powerAction: vi.fn(),
  savePowerSchedule: vi.fn(),
  getHostNetwork: vi.fn(),
  listPorts: vi.fn(),
  getYardStatus: vi.fn(),
  checkYardUpdate: vi.fn(),
  startYardUpdate: vi.fn(),
  saveYardToken: vi.fn(),
  clearYardToken: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const system: HostSystem = {
  hostname: 'orchard', prettyName: 'Orchard', timezone: 'Europe/Amsterdam', timezones: ['Europe/Amsterdam', 'UTC'],
  ntp: { available: true, enabled: true, synchronized: true }, locale: 'en_US.UTF-8', locales: ['C.UTF-8', 'en_US.UTF-8'],
};
const docker: HostService = { unit: 'docker.service', name: 'Docker', purpose: 'Runs your apps', description: '', state: 'active', sub: 'running', enabled: true, restartWarning: 'Restarting Docker restarts every app.' };
const ssh: HostService = { unit: 'ssh.service', name: 'SSH', purpose: 'Remote login', description: '', state: 'failed', sub: 'failed', enabled: true };
const power: HostPower = { schedule: { enabled: false, time: '04:00', days: [], lastRun: '' }, busy: ['backup.run b1'], pending: null };

function yard(patch: Partial<YardStatus> = {}): YardStatus {
  return { version: '0.1.0', image: 'ghcr.io/jessevl/yard:latest', canUpdate: true, currentIsRelease: true, updateAvailable: false, tokenSet: false, updatingJob: '', check: { state: 'never' }, lastOutcome: null, ...patch };
}

const job = { id: 'j1', kind: 'host.restart', resource: 'host:power', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' };

beforeEach(() => {
  vi.clearAllMocks();
  api.getHostSystem.mockResolvedValue(system);
  api.listHostServices.mockResolvedValue([docker, ssh]);
  api.getHostPower.mockResolvedValue(power);
  api.getJob.mockResolvedValue(job);
  api.getJournal.mockResolvedValue({ entries: [], next: '' });
  useHostSystemStore.setState({ system: null, hardware: null, services: null, power: null, error: null, saveError: null });
  useHostNetworkStore.setState({ network: null, ports: null, error: null });
  useYardUpdateStore.setState({ status: null, error: null, actionError: null, checking: false, updating: false, offline: false, jobId: null });
});

describe('Hardware', () => {
  it('lists the processor, memory, graphics nodes and disks', async () => {
    api.getHostHardware.mockResolvedValue({
      cpu: { model: 'Intel N100', cores: 4, threads: 4 }, memory: { total: 16e9, swapTotal: 0 },
      disks: [{ name: 'nvme0n1', path: '/dev/nvme0n1', model: 'WD Blue', serial: 'S1', size: 5e11, kind: 'NVMe' }],
      gpus: [{ slot: '0000:00:02.0', vendor: 'Intel', vendorId: '0x8086', deviceId: '0x46d1', class: 'VGA', driver: 'i915', nodes: ['/dev/dri/renderD128'] }],
      sensors: { temps: [{ chip: 'coretemp', label: 'Package', value: 48 }], fans: [] },
    });
    render(<HardwarePage />);
    expect(await screen.findByText('Intel N100')).toBeInTheDocument();
    expect(screen.getByText('/dev/dri/renderD128')).toBeInTheDocument();
    expect(screen.getAllByText('48 °C').length).toBeGreaterThan(0);
    expect(screen.getByText('WD Blue')).toBeInTheDocument();
  });
});

describe('Services', () => {
  it('shows states in words and restarts a plain service at once', async () => {
    api.restartHostService.mockResolvedValue({ ...ssh, state: 'active' });
    render(<ServicesPage />);
    const row = await screen.findByTestId('service-ssh.service');
    expect(within(row).getByText('Failed')).toBeInTheDocument();
    fireEvent.click(within(row).getByRole('button', { name: 'Restart SSH' }));
    await waitFor(() => expect(api.restartHostService).toHaveBeenCalledWith('ssh.service', false));
  });

  it('asks before restarting Docker and then sends the confirmation', async () => {
    api.restartHostService.mockResolvedValue(docker);
    render(<ServicesPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Restart Docker' }));
    expect(api.restartHostService).not.toHaveBeenCalled();
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Restarting Docker restarts every app.');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Restart Docker' }));
    await waitFor(() => expect(api.restartHostService).toHaveBeenCalledWith('docker.service', true));
  });
});

describe('Host logs', () => {
  const entry = { cursor: 'c1', time: '2026-10-30T09:12:01Z', unit: 'docker.service', identifier: 'dockerd', pid: 1, priority: 3, level: 'error' as const, message: 'boom', boot: 'b' };

  it('shows entries with the level in words and sends the filters when searching', async () => {
    api.getJournal.mockResolvedValue({ entries: [entry], next: 'c1' });
    render(<HostLogsPage />);
    expect(await screen.findByText('boom')).toBeInTheDocument();
    expect(screen.getByText('Error')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Service'), { target: { value: 'docker.service' } });
    fireEvent.change(screen.getByLabelText('Search'), { target: { value: 'timeout' } });
    fireEvent.click(screen.getByLabelText('This boot only'));
    fireEvent.click(screen.getByRole('button', { name: 'Search' }));
    await waitFor(() => expect(api.getJournal).toHaveBeenLastCalledWith({ unit: 'docker.service', q: 'timeout', regex: false, boot: true, range: '24h', limit: 200 }));
  });

  it('searches the last 24 hours by default and sends a wider range when asked', async () => {
    render(<HostLogsPage />);
    fireEvent.change(screen.getByLabelText('Search'), { target: { value: 'oom' } });
    expect(screen.getByLabelText('Search covers')).toHaveValue('24h');
    fireEvent.change(screen.getByLabelText('Search covers'), { target: { value: 'all' } });
    fireEvent.click(screen.getByRole('button', { name: 'Search' }));
    await waitFor(() => expect(api.getJournal).toHaveBeenLastCalledWith({ unit: undefined, q: 'oom', regex: false, boot: false, range: 'all', limit: 200 }));
  });

  it('asks for older entries with the cursor, and follows when switched on', async () => {
    api.getJournal.mockResolvedValueOnce({ entries: [entry], next: 'c1' }).mockResolvedValueOnce({ entries: [{ ...entry, cursor: 'c0', message: 'older' }], next: '' });
    render(<HostLogsPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Older entries' }));
    expect(await screen.findByText('older')).toBeInTheDocument();
    expect(api.getJournal).toHaveBeenLastCalledWith({ limit: 200, cursor: 'c1' });
    fireEvent.click(screen.getByRole('switch', { name: 'Follow' }));
    expect(api.followJournal).toHaveBeenCalledTimes(1);
  });
});

describe('Power', () => {
  it('keeps the restart off until the server name is typed, then sends it', async () => {
    api.powerAction.mockResolvedValue({ jobId: 'j1', kind: 'host.restart', resource: 'host:power' });
    render(<PowerPage />);
    expect(await screen.findByTestId('power-busy')).toHaveTextContent('backup.run b1');
    // The danger zone's row opens in place to ask for the server's name.
    fireEvent.click(within(screen.getByTestId('row-restart')).getByRole('button', { name: /^Restart the server/ }));
    const row = screen.getByRole('group', { name: 'Restart the server' });
    const go = within(row).getByRole('button', { name: 'Restart the server' });
    expect(go).toBeDisabled();
    await waitFor(() => expect(within(row).getByLabelText('Type orchard to confirm')).toBeInTheDocument());
    fireEvent.change(within(row).getByLabelText('Type orchard to confirm'), { target: { value: 'Orchard' } });
    fireEvent.click(go);
    await waitFor(() => expect(api.powerAction).toHaveBeenCalledWith('restart', 'Orchard'));
    expect(await screen.findByText('Restarting the server')).toBeInTheDocument();
  });

  it('saves the scheduled restart as each part changes: the switch, the time, the weekdays', async () => {
    const at = (time: string, days: number[]) => ({ ...power, schedule: { enabled: true, time, days, lastRun: '' } });
    api.savePowerSchedule.mockResolvedValueOnce(at('04:00', [])).mockResolvedValueOnce(at('05:00', [])).mockResolvedValueOnce(at('05:00', [1]));
    render(<PowerPage />);
    fireEvent.click(await screen.findByRole('switch', { name: /Restart the server on a schedule/ }));
    await waitFor(() => expect(api.savePowerSchedule).toHaveBeenLastCalledWith({ enabled: true, time: '04:00', days: [] }));
    const field = await screen.findByLabelText('At');
    fireEvent.change(field, { target: { value: '05:00' } });
    fireEvent.blur(field);
    await waitFor(() => expect(api.savePowerSchedule).toHaveBeenLastCalledWith({ enabled: true, time: '05:00', days: [] }));
    fireEvent.click(await screen.findByRole('button', { name: 'Mon' }));
    await waitFor(() => expect(api.savePowerSchedule).toHaveBeenLastCalledWith({ enabled: true, time: '05:00', days: [1] }));
  });
});

describe('Time and language', () => {
  it('saves each part on its own and shows the server refusal', async () => {
    api.saveHostSystem.mockResolvedValueOnce({ ...system, timezone: 'UTC' });
    render(<TimePage />);
    fireEvent.click(await screen.findByRole('combobox', { name: 'Time zone' }));
    fireEvent.click(await screen.findByRole('option', { name: 'UTC' }));
    await waitFor(() => expect(api.saveHostSystem).toHaveBeenCalledWith({ timezone: 'UTC' }));
    api.saveHostSystem.mockRejectedValueOnce(new ClientResponseError({ status: 400, response: { status: 400, message: 'That name is not allowed.' } }));
    // The row says what the name changes before it is opened, and opens in place to the field.
    const row = screen.getByTestId('row-hostname');
    expect(row).toHaveTextContent('orchard.local');
    fireEvent.click(within(row).getByRole('button', { name: /^Host name/ }));
    fireEvent.change(within(row).getByRole('textbox', { name: 'Host name' }), { target: { value: 'bad name' } });
    fireEvent.click(within(row).getByRole('button', { name: 'Save' }));
    expect(await within(row).findByRole('alert')).toHaveTextContent('That name is not allowed.');
    expect(api.saveHostSystem).toHaveBeenLastCalledWith({ hostname: 'bad name' });
  });

  it('turns network time off with exactly that setting', async () => {
    api.saveHostSystem.mockResolvedValue({ ...system, ntp: { available: true, enabled: false, synchronized: false } });
    render(<TimePage />);
    fireEvent.click(await screen.findByRole('switch', { name: /Set the clock from the internet/ }));
    await waitFor(() => expect(api.saveHostSystem).toHaveBeenCalledWith({ ntp: false }));
  });
});

describe('Yard tile', () => {
  it('asks for a GitHub token while the repository is private, and never shows a saved one', async () => {
    api.getYardStatus.mockResolvedValue(yard({ check: { state: 'cant_check', reason: 'needs_token', message: 'private' } }));
    api.saveYardToken.mockResolvedValue(yard({ tokenSet: true }));
    api.checkYardUpdate.mockResolvedValue(yard({ tokenSet: true }));
    render(<YardTile />);
    expect(await screen.findByText(/add a GitHub token/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'GitHub token…' }));
    const field = await screen.findByLabelText('Token');
    expect(field).toHaveAttribute('type', 'password');
    fireEvent.change(field, { target: { value: 'ghp_x' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save token' }));
    await waitFor(() => expect(api.saveYardToken).toHaveBeenCalledWith('ghp_x'));
  });

  it('warns about a fine-grained token before it is saved, and says when the image cannot be reached', async () => {
    api.getYardStatus.mockResolvedValue(yard({ updateAvailable: true, check: { state: 'ok', note: 'ghcr.io refused the sign-in for ghcr.io/jessevl/yard, so an update would fail at the pull.', latest: { version: '0.2.0', tag: 'v0.2.0', image: '', digest: '', notes: '', url: 'https://example.test', publishedAt: '2026-10-30T09:58:00Z' } } }));
    render(<YardTile />);
    expect(await screen.findByText(/an update would fail at the pull/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'GitHub token…' }));
    fireEvent.change(screen.getByLabelText('Token'), { target: { value: 'github_pat_11ABC' } });
    expect(screen.getByText(/ghcr.io refuses it for the image/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Token'), { target: { value: 'ghp_ok' } });
    expect(screen.queryByText(/ghcr.io refuses it for the image/)).toBeNull();
  });

  it('updates only after confirming, and starts the job', async () => {
    api.getYardStatus.mockResolvedValue(yard({ updateAvailable: true, check: { state: 'ok', latest: { version: '0.2.0', tag: 'v0.2.0', image: '', digest: '', notes: 'Fixes', url: 'https://example.test', publishedAt: '2026-10-30T09:58:00Z' } } }));
    api.startYardUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<YardTile />);
    expect(await screen.findByText('Update ready')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /What’s new/ }));
    const notes = await screen.findByRole('dialog');
    expect(within(notes).getByText('Fixes')).toBeInTheDocument();
    fireEvent.keyDown(notes, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: 'Update to 0.2.0…' }));
    expect(api.startYardUpdate).not.toHaveBeenCalled();
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Update now' }));
    await waitFor(() => expect(api.startYardUpdate).toHaveBeenCalledTimes(1));
  });

  it('goes offline while Yard is replaced and shows the outcome when it is back', async () => {
    useYardUpdateStore.setState({ status: yard(), updating: true, jobId: 'j1' });
    api.getYardStatus.mockRejectedValueOnce(new ClientResponseError({ status: 0, response: {} }));
    await useYardUpdateStore.getState().load();
    expect(useYardUpdateStore.getState().offline).toBe(true);
    expect(useYardUpdateStore.getState().status).not.toBeNull();
    const outcome = { status: 'succeeded' as const, message: 'Yard 0.2.0 is running.', fromImage: '', toImage: '', fromVersion: '0.1.0', toVersion: '0.2.0', startedAt: '', finishedAt: '2026-10-30T10:00:00Z', steps: [], jobId: 'j1' };
    api.getYardStatus.mockResolvedValue(yard({ version: '0.2.0', lastOutcome: outcome }));
    await useYardUpdateStore.getState().load();
    expect(useYardUpdateStore.getState().offline).toBe(false);
    expect(useYardUpdateStore.getState().updating).toBe(false);
    render(<YardTile />);
    expect(await screen.findByText('Updated')).toBeInTheDocument();
  });
});

describe('Connection page', () => {
  it('shows the box, router and internet, and the ports by purpose, read only and calm', async () => {
    api.getHostNetwork.mockResolvedValue({
      readOnly: true,
      interfaces: [{ name: 'eno1', kind: 'ethernet', state: 'up', mac: '52:54:00:12:34:56', mtu: 1500, speedMbps: 1000, addresses: ['192.168.1.20/24'], default: true, config: { source: 'netplan', method: 'dhcp', file: '', addresses: [], gateway: '192.168.1.1', dns: [] } }],
      dns: ['192.168.1.1'], dnsSource: 'systemd-resolved', defaultRoutes: [{ family: 'ipv4', gateway: '192.168.1.1', interface: 'eno1' }],
    });
    api.listPorts.mockResolvedValue([
      { protocol: 'tcp', address: '0.0.0.0', port: 445, public: true, pid: 900, process: 'smbd' },
      { protocol: 'tcp6', address: '::', port: 445, public: true, pid: 900, process: 'smbd' },
      { protocol: 'tcp', address: '127.0.0.1', port: 5432, public: false, process: 'postgres', container: 'immich-db-1', app: 'immich' },
    ]);
    render(<ConnectionPage />);
    expect(await screen.findByRole('img', { name: 'This box 192.168.1.20, router 192.168.1.1, internet' })).toBeInTheDocument();
    expect(screen.getByText('DNS too')).toBeInTheDocument();
    expect(screen.getByTestId('dhcp-note')).toHaveTextContent('Reserve 192.168.1.20 for this box in your router');
    expect(await screen.findByText('File sharing')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Open port 445' })).toHaveLength(1);
    expect(screen.queryByText('Worth a look')).toBeNull();
    // Still read only: nothing here changes an address.
    expect(screen.queryByRole('button', { name: /save|apply|change|delete|remove|set /i })).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('flags only an app’s own port open to the whole network, with what to do', async () => {
    api.getHostNetwork.mockResolvedValue({ readOnly: true, interfaces: [], dns: [], dnsSource: '', defaultRoutes: [] });
    api.listPorts.mockResolvedValue([
      { protocol: 'tcp', address: '0.0.0.0', port: 8096, public: true, process: 'docker-proxy', container: 'jellyfin-1', app: 'jellyfin' },
      { protocol: 'tcp', address: '0.0.0.0', port: 22, public: true, process: 'sshd' },
    ]);
    render(<ConnectionPage />);
    const flagged = await screen.findByText('jellyfin, directly');
    expect(flagged.closest('li')).toHaveTextContent('Worth a look');
    expect(flagged.closest('li')).toHaveTextContent('Turn off the published port in the app');
    expect(screen.getByText('SSH').closest('li')).not.toHaveTextContent('Worth a look');
  });
});
