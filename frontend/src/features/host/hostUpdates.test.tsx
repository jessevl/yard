/**
 * @file hostUpdates.test.tsx
 * @description Host updates against a mocked API: the list shows security first with a word and the held Docker row; Install starts the job and shows its log; the restart button stays off until `restart` is typed and the request carries it; the switches send exactly their setting; the schedule choices send the schedule; the Docker update shows its steps and the page copes with Yard going away and coming back.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DockerUpdateState, HostUpdates } from '@/api';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { DockerUpdateCard } from './DockerUpdateCard';
import { HostUpdatesPage } from './HostUpdatesPage';
import { InstallPlanPanel } from './InstallPlanPanel';
import { nextOccurrence } from './hostUpdatesText';

const api = vi.hoisted(() => ({
  getHostUpdates: vi.fn(),
  checkHostUpdates: vi.fn(),
  installHostUpdates: vi.fn(),
  saveHostUpdateSettings: vi.fn(),
  scheduleHostInstall: vi.fn(),
  restartHost: vi.fn(),
  getDockerUpdate: vi.fn(),
  startDockerUpdate: vi.fn(),
  getJob: vi.fn(),
  getYardStatus: vi.fn(),
  checkYardUpdate: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const docker: DockerUpdateState = { installed: true, version: '5:27.3.1-1~debian.12~bookworm', pending: [], available: false, last: null };

function state(patch: Partial<HostUpdates> = {}): HostUpdates {
  return {
    checkedAt: '2026-11-02 03:30:12.000Z',
    checkError: '',
    packages: [
      { name: 'libc6', old: '2.39-1', new: '2.39-2', security: true, origins: [], arch: 'amd64' },
      { name: 'samba', old: '4.19.1', new: '4.19.2', security: false, origins: [], arch: 'amd64' },
    ],
    removals: [],
    counts: { total: 2, security: 1, regular: 1 },
    restart: { required: false, reasons: [], kernel: { running: '6.1.0-25-amd64', newest: '6.1.0-25-amd64' } },
    settings: { autoRestart: false, unattended: true, schedule: { mode: 'off', time: '03:30', at: null } },
    unattended: { enabled: true, installed: true, confCurrent: true },
    docker,
    busy: false,
    ...patch,
  };
}

const job = { id: 'j1', kind: 'host.updates.install', resource: 'host', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' };

beforeEach(() => {
  vi.clearAllMocks();
  api.getHostUpdates.mockResolvedValue(state());
  api.getJob.mockResolvedValue(job);
  const yard = { version: '0.3.9', image: 'ghcr.io/jessevl/yard:latest', canUpdate: true, currentIsRelease: true, updateAvailable: false, tokenSet: false, updatingJob: '', check: { state: 'ok' as const, checkedAt: '2026-11-02 03:30:12.000Z' }, lastOutcome: null };
  api.getYardStatus.mockResolvedValue(yard);
  api.checkYardUpdate.mockResolvedValue(yard);
  useYardUpdateStore.setState({ status: null, error: null, actionError: null, checking: false, updating: false, offline: false, jobId: null });
  useHostUpdatesStore.setState({ data: null, error: null, actionError: null, offline: false, run: null });
});

describe('Host updates page', () => {
  it('lists the packages grouped, security first, with the counts, and the Docker engine apart', async () => {
    api.getHostUpdates.mockResolvedValue(
      state({
        restart: { required: true, reasons: ['libc6'], kernel: { running: '6.1.0-25', newest: '6.1.0-27' } },
        docker: { ...docker, available: true, pending: [{ name: 'docker-ce', old: '5:27.3.1', new: '5:27.4.0', security: false, origins: [], arch: 'amd64' }] },
      }),
    );
    render(<HostUpdatesPage />);
    const table = await screen.findByTestId('host-packages');
    const groups = within(table).getAllByRole('group');
    expect(groups.map((g) => g.getAttribute('aria-label'))).toEqual(['Security updates', 'Regular updates']);
    expect(within(groups[0] as HTMLElement).getByText('libc6')).toBeInTheDocument();
    expect(within(groups[0] as HTMLElement).getByText('needs a restart')).toBeInTheDocument();
    expect(within(groups[1] as HTMLElement).queryByText('needs a restart')).not.toBeInTheDocument();
    expect(within(table).getByText('Security')).toBeInTheDocument();
    expect(within(table).getByText('Regular')).toBeInTheDocument();
    expect(screen.getByTestId('waiting-count')).toHaveTextContent('2');
    expect(screen.getByText('6.1.0-25 → 6.1.0-27')).toBeInTheDocument();
    const engine = screen.getByRole('region', { name: 'Docker engine' });
    expect(within(engine).getByText('27.3.1 → 27.4.0')).toBeInTheDocument();
    expect(within(engine).getByRole('button', { name: 'Update Docker…' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Install 2 updates…' })).toBeEnabled();
  });

  it('shows Yard as its own tile, and Check now checks the host and Yard together', async () => {
    api.checkHostUpdates.mockResolvedValue({ jobId: 'j1' });
    render(<HostUpdatesPage />);
    const tile = await screen.findByRole('region', { name: 'Yard' });
    expect(await within(tile).findByText('Up to date')).toBeInTheDocument();
    expect(within(tile).getByText('0.3.9')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
    await waitFor(() => expect(api.checkHostUpdates).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(api.checkYardUpdate).toHaveBeenCalledTimes(1));
  });

  it('shows only the first rows of a long group and the rest on request', async () => {
    const packages = Array.from({ length: 8 }, (_, i) => ({ name: `pkg${i}`, old: '1', new: '2', security: false, origins: [], arch: 'amd64' }));
    api.getHostUpdates.mockResolvedValue(state({ packages, counts: { total: 8, security: 0, regular: 8 } }));
    render(<HostUpdatesPage />);
    const table = await screen.findByTestId('host-packages');
    expect(within(table).queryByText('pkg7')).not.toBeInTheDocument();
    fireEvent.click(within(table).getByRole('button', { name: 'Show 3 more' }));
    expect(within(table).getByText('pkg7')).toBeInTheDocument();
  });

  it('Install opens the steps; Install there starts the job and shows its log dialog', async () => {
    api.installHostUpdates.mockResolvedValue({ jobId: 'j1', kind: 'host.updates.install', resource: 'host' });
    render(<HostUpdatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install 2 updates…' }));
    const steps = await screen.findByTestId('install-dialog');
    for (const title of ['When', 'Restart', 'Come back']) expect(within(steps).getByText(title)).toBeInTheDocument();
    expect(api.installHostUpdates).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Install' }));
    expect(await screen.findByText('Installing updates')).toBeInTheDocument();
    expect(api.installHostUpdates).toHaveBeenCalledTimes(1);
    expect(api.followJobLog).toHaveBeenCalledWith('j1', expect.anything());
  });

  it('shows a refused start (409) in words', async () => {
    api.checkHostUpdates.mockRejectedValue(new ClientResponseError({ status: 409, response: { status: 409, message: 'Another host update is running.' } }));
    render(<HostUpdatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Another host update is running.');
  });

  it('keeps the restart off until the word is typed, then sends it with the share warning choice', async () => {
    api.getHostUpdates.mockResolvedValue(state({ restart: { required: true, reasons: ['libc6'], kernel: { running: '6.1.0-25', newest: '6.1.0-27' } } }));
    api.restartHost.mockResolvedValue({ jobId: 'j2', kind: 'host.restart', resource: 'host' });
    render(<HostUpdatesPage />);
    expect(await screen.findByTestId('restart-state')).toHaveTextContent('Needed');
    fireEvent.click(screen.getByRole('button', { name: 'Restart…' }));
    const dialog = await screen.findByRole('dialog');
    const go = within(dialog).getByRole('button', { name: 'Restart the server' });
    expect(go).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText('Type restart to confirm'), { target: { value: 'resta' } });
    expect(go).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText('Type restart to confirm'), { target: { value: 'restart' } });
    fireEvent.click(within(dialog).getByLabelText(/Warn share users first/));
    expect(go).toBeEnabled();
    fireEvent.click(go);
    await waitFor(() => expect(api.restartHost).toHaveBeenCalledWith('restart', false));
  });

  it('turns automatic security updates off with exactly that setting', async () => {
    api.saveHostUpdateSettings.mockResolvedValue({ settings: state().settings });
    render(<HostUpdatesPage />);
    fireEvent.click(await screen.findByRole('switch', { name: 'Install security updates automatically' }));
    await waitFor(() => expect(api.saveHostUpdateSettings).toHaveBeenCalledWith({ unattended: false }));
  });
});

describe('InstallDialog', () => {
  it('sets a one-off time instead of installing when "Once" is chosen', async () => {
    api.scheduleHostInstall.mockResolvedValue(state().settings);
    render(<HostUpdatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install 2 updates…' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByLabelText(/Once, at a time/));
    fireEvent.change(within(dialog).getByLabelText(/At \(next time/), { target: { value: '04:00' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Set the time' }));
    await waitFor(() => expect(api.scheduleHostInstall).toHaveBeenCalledTimes(1));
    expect(api.scheduleHostInstall).toHaveBeenCalledWith(expect.stringMatching(/T.*Z$/));
    expect(api.installHostUpdates).not.toHaveBeenCalled();
  });

  it('saves the restart-on-its-own switch as it is flipped, sending only that setting', async () => {
    api.saveHostUpdateSettings.mockResolvedValue({ settings: state().settings });
    render(<HostUpdatesPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Install 2 updates…' }));
    const dialog = await screen.findByRole('dialog');
    const sw = within(dialog).getByRole('switch', { name: /Restart on its own/ });
    expect(sw).toHaveAttribute('aria-checked', 'false');
    fireEvent.click(sw);
    expect(api.saveHostUpdateSettings).toHaveBeenCalledWith({ autoRestart: true });
  });
});

describe('InstallPlanPanel', () => {
  it('has auto-restart off by default and sends only that setting when switched', () => {
    api.saveHostUpdateSettings.mockResolvedValue({ settings: state().settings });
    render(<InstallPlanPanel settings={state().settings} />);
    const sw = screen.getByRole('switch', { name: /Restart on its own/ });
    expect(sw).toHaveAttribute('aria-checked', 'false');
    fireEvent.click(sw);
    expect(api.saveHostUpdateSettings).toHaveBeenCalledWith({ autoRestart: true });
  });

  it('choosing every night saves the nightly schedule at the shown time', () => {
    api.saveHostUpdateSettings.mockResolvedValue({ settings: state().settings });
    render(<InstallPlanPanel settings={state().settings} />);
    fireEvent.click(screen.getByLabelText('Every night'));
    expect(api.saveHostUpdateSettings).toHaveBeenCalledWith({ schedule: { mode: 'nightly', time: '03:30' } });
  });

  it('choosing now clears a nightly schedule', () => {
    const settings = { ...state().settings, schedule: { mode: 'nightly' as const, time: '04:00', at: null } };
    api.saveHostUpdateSettings.mockResolvedValue({ settings });
    render(<InstallPlanPanel settings={settings} />);
    fireEvent.click(screen.getByLabelText(/Now, when I choose Install/));
    expect(api.saveHostUpdateSettings).toHaveBeenCalledWith({ schedule: { mode: 'off' } });
  });
});

describe('Docker update', () => {
  const running: DockerUpdateState = {
    ...docker,
    available: true,
    last: { id: 'r', status: 'running', step: 'upgraded', fromVersion: '1', toVersion: '2', error: '', apps: ['immich'], results: [], attempts: 2, startedAt: '', finishedAt: '' },
  };

  it('shows the steps with the finished ones done and the next one in progress', () => {
    render(<DockerUpdateCard docker={running} offline={false} blocked onStart={async () => true} />);
    const steps = screen.getByTestId('docker-steps');
    expect(within(steps).getByText('Updated Docker').parentElement).toHaveTextContent('(done)');
    expect(within(steps).getByText('Held the packages again').parentElement).toHaveTextContent('(in progress)');
    expect(within(steps).getByText('Started the apps').parentElement).toHaveTextContent('(waiting)');
    expect(screen.getByText(/Yard has restarted 1 time meanwhile/)).toBeInTheDocument();
  });

  it('asks first, then starts the update', async () => {
    const onStart = vi.fn(async () => true);
    render(<DockerUpdateCard docker={{ ...docker, available: true, pending: [{ name: 'docker-ce', old: 'a', new: '5:27.4.0', security: false, origins: [], arch: 'amd64' }] }} offline={false} blocked={false} onStart={onStart} />);
    fireEvent.click(screen.getByRole('button', { name: 'Update Docker…' }));
    expect(onStart).not.toHaveBeenCalled();
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Update Docker' }));
    await waitFor(() => expect(onStart).toHaveBeenCalledTimes(1));
  });

  it('copes with Yard going away and coming back', async () => {
    useHostUpdatesStore.setState({ data: state({ docker: running }) });
    api.getDockerUpdate.mockRejectedValueOnce(new ClientResponseError({ status: 0, response: {} }));
    await useHostUpdatesStore.getState().loadDocker();
    expect(useHostUpdatesStore.getState().offline).toBe(true);
    expect(useHostUpdatesStore.getState().data?.docker.last?.status).toBe('running');
    api.getDockerUpdate.mockResolvedValueOnce({ ...running, last: { ...(running.last as NonNullable<typeof running.last>), status: 'succeeded', step: 'verified' } });
    await useHostUpdatesStore.getState().loadDocker();
    expect(useHostUpdatesStore.getState().offline).toBe(false);
    expect(useHostUpdatesStore.getState().data?.docker.last?.status).toBe('succeeded');
  });

  it('says Yard is restarting while it is offline', () => {
    render(<DockerUpdateCard docker={running} offline blocked onStart={async () => true} />);
    expect(screen.getByTestId('docker-offline')).toHaveTextContent('Yard is restarting');
  });
});

describe('nextOccurrence', () => {
  it('is today when the time is ahead and tomorrow when it has passed', () => {
    const now = new Date(2026, 10, 2, 10, 0, 0);
    expect(new Date(nextOccurrence('11:30', now)).getDate()).toBe(2);
    expect(new Date(nextOccurrence('09:00', now)).getDate()).toBe(3);
  });
});
