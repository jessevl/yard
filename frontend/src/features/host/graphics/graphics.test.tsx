/**
 * @file graphics.test.tsx
 * @description The graphics card in Host › Compass and Host › Hardware against a mocked API: nothing without a card or when it is ready, each state's word, sentence and one action, the confirmation (what is installed, how much is downloaded, NVIDIA's source, the restart) and starting the setup, its log with the restart at the end, a failure with its reason and Try again, something in the way, and the typed restart.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { CompassStatus, GraphicsPlan, GraphicsStatus, HostSample } from '@/api';
import { useCompassStore } from '@/stores/compassStore';
import { useHostStore } from '@/stores/hostStore';
import { useGraphicsStore } from '@/stores/graphicsStore';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useJobsStore } from '@/stores/jobsStore';
import { CompassPage } from '../CompassPage';
import { HardwarePage } from '../HardwarePage';

const api = vi.hoisted(() => ({
  getGraphics: vi.fn(),
  getGraphicsPlan: vi.fn(),
  setUpGraphics: vi.fn(),
  getCompass: vi.fn(),
  getCompassInsight: vi.fn(() => Promise.resolve({ available: false })),
  getCompassHistory: vi.fn(() => Promise.resolve({ range: '24h', resolution: 'raw', step: 30, from: 0, to: 0, series: {} })),
  getHostHardware: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  restartHost: vi.fn(),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));
vi.mock('@tanstack/react-router', async (importOriginal) => ({ ...(await importOriginal<typeof import('@tanstack/react-router')>()), Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a> }));
vi.mock('@/lib/useTopic', () => ({ useTopic: () => undefined }));

const card = { slot: '0000:01:00.0', deviceId: '0x2531', name: 'NVIDIA RTX A2000' };

function graphics(patch: Partial<GraphicsStatus> = {}): GraphicsStatus {
  return { state: 'driverMissing', message: 'The card is not used yet: this server has no NVIDIA driver.', card, driver: { running: '', installed: '' }, toolkit: false, canSetUp: true, job: null, ...patch };
}

const plan: GraphicsPlan = { driver: '595', needsDriver: true, packages: ['nvidia-headless-no-dkms-595-server-open', 'nvidia-container-toolkit'], download: 185_000_000, addsSource: true, problem: '' };

const compass: CompassStatus = { on: true, installed: true, state: 'ready', version: '0.5.0', device: 'cpu', gpu: { present: true, name: card.name, usable: false }, models: {}, tasks: 0, loading: [], apps: [], disk: { models: 0, cache: 0 } };

function job(status: string, patch: Record<string, unknown> = {}) {
  return { id: 'g1', kind: 'graphics.setup', resource: 'host:apt', status, progress: 40, message: 'Downloading the packages', actor: '', error: '', created: '', started: '', finished: '', ...patch };
}

beforeEach(() => {
  vi.clearAllMocks();
  useCompassStore.setState({ status: null, error: null, busy: null });
  useGraphicsStore.setState({ status: null, dialog: null, jobId: null });
  useHostUpdatesStore.setState({ run: null, offline: false, actionError: null });
  useHostSystemStore.setState({ hardware: null, error: null });
  useJobsStore.setState({ jobs: {} });
  api.getCompass.mockResolvedValue(compass);
  api.getGraphics.mockResolvedValue(graphics());
  api.getGraphicsPlan.mockResolvedValue(plan);
  api.setUpGraphics.mockResolvedValue({ job: { id: 'g1' } });
  api.getJob.mockResolvedValue(job('running'));
});

describe('the graphics card in Host › Compass', () => {
  it.each([
    ['tooOld', 'Too old'],
    ['unsupported', 'Set up by hand'],
    ['driverOld', 'Old driver'],
  ] as const)('%s says why and offers nothing', async (state, word) => {
    api.getGraphics.mockResolvedValue(graphics({ state, message: 'Why it is so.', canSetUp: false }));
    render(<CompassPage />);
    const row = await screen.findByTestId('row-graphics');
    expect(within(row).getByText(word)).toBeInTheDocument();
    expect(within(row).getByText('NVIDIA RTX A2000')).toBeInTheDocument();
    expect(within(row).queryByRole('button')).toBeNull();
    expect(screen.getByTestId('graphics-note')).toHaveTextContent('Why it is so.');
  });

  it('says nothing without a card or when it is ready', async () => {
    api.getGraphics.mockResolvedValue(graphics({ state: 'ready', message: 'Apps can use the card.', canSetUp: false }));
    const { unmount } = render(<CompassPage />);
    await screen.findByTestId('compass-state');
    await waitFor(() => expect(useGraphicsStore.getState().status?.state).toBe('ready'));
    expect(screen.queryByTestId('row-graphics')).toBeNull();
    unmount();
    api.getGraphics.mockResolvedValue(graphics({ state: 'none', message: '', card: null, canSetUp: false }));
    render(<CompassPage />);
    await waitFor(() => expect(useGraphicsStore.getState().status?.state).toBe('none'));
    expect(screen.queryByTestId('row-graphics')).toBeNull();
    expect(screen.queryByTestId('graphics-note')).toBeNull();
  });

  it('sets the card up after a confirmation and ends in a restart', async () => {
    render(<CompassPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Set up… graphics card' }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText('NVIDIA driver 595 and NVIDIA Container Toolkit')).toBeInTheDocument();
    expect(dialog).toHaveTextContent('About 185 MB');
    expect(dialog).toHaveTextContent('AddsNVIDIA’s package source');
    expect(dialog).toHaveTextContent('The server must restart');
    expect(api.setUpGraphics).not.toHaveBeenCalled();
    api.getGraphics.mockResolvedValue(graphics({ canSetUp: false, job: { id: 'g1', status: 'running' } }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Set up' }));
    await waitFor(() => expect(screen.getByTestId('host-job-outcome')).toHaveTextContent('Setting up · Downloading the packages'));
    expect(api.followJobLog).toHaveBeenCalledWith('g1', expect.anything());
    expect(within(screen.getByTestId('row-graphics')).getByText('Setting up')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Restart…' })).toBeNull();

    api.getGraphics.mockResolvedValue(graphics({ state: 'restart', message: 'The driver is installed. Restart the server to start using the card.', canSetUp: false }));
    act(() => useJobsStore.setState({ jobs: { g1: job('succeeded') as never } }));
    expect(await screen.findByTestId('host-job-outcome')).toHaveTextContent('The graphics card is set up. Restart the server to start using it.');
    fireEvent.click(screen.getByRole('button', { name: 'Restart…' }));
    const restart = await screen.findByRole('dialog');
    const go = within(restart).getByRole('button', { name: 'Restart the server' });
    expect(go).toBeDisabled();
    api.restartHost.mockResolvedValue({ jobId: 'r1' });
    fireEvent.change(within(restart).getByLabelText('Type restart to confirm'), { target: { value: 'restart' } });
    fireEvent.click(go);
    await waitFor(() => expect(api.restartHost).toHaveBeenCalledWith('restart', true));
    expect(await screen.findByText(/Yard is unreachable while the server restarts/)).toBeInTheDocument();
  });

  it('offers the restart again later', async () => {
    api.getGraphics.mockResolvedValue(graphics({ state: 'restart', message: 'The driver is installed.', canSetUp: false }));
    render(<CompassPage />);
    const row = await screen.findByTestId('row-graphics');
    expect(within(row).getByText('Restart needed')).toBeInTheDocument();
    fireEvent.click(within(row).getByRole('button', { name: 'Restart… the server' }));
    expect(await screen.findByRole('dialog')).toHaveTextContent('Restart the server');
  });

  it('says why a setup failed, shows its log and tries again', async () => {
    const error = 'Not every package could be downloaded. Check this server’s internet connection, then try again.';
    api.getGraphics.mockResolvedValue(graphics({ job: { id: 'g0', status: 'failed', error } }));
    render(<CompassPage />);
    const row = await screen.findByTestId('row-graphics');
    expect(within(row).getByText('Setup failed')).toBeInTheDocument();
    expect(screen.getByTestId('graphics-note')).toHaveTextContent(error);
    fireEvent.click(screen.getByRole('button', { name: 'Show what happened' }));
    await waitFor(() => expect(api.followJobLog).toHaveBeenCalledWith('g0', expect.anything()));
    fireEvent.click(screen.getByRole('button', { name: 'Hide' }));
    fireEvent.click(within(row).getByRole('button', { name: /^Try again/ }));
    expect(await screen.findByTestId('graphics-setup')).toBeInTheDocument();
  });

  it('does not start when something is in the way', async () => {
    api.getGraphicsPlan.mockResolvedValue({ ...plan, problem: 'Other NVIDIA packages on this server are in the way.' });
    render(<CompassPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Set up… graphics card' }));
    expect(await screen.findByText('Other NVIDIA packages on this server are in the way.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Set up' })).toBeDisabled();
  });

  it('keeps the confirmation open when the server refuses', async () => {
    api.setUpGraphics.mockRejectedValue(Object.assign(new Error('x'), { status: 409, response: { message: 'The graphics card is being set up already.' } }));
    render(<CompassPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Set up… graphics card' }));
    const go = screen.getByRole('button', { name: 'Set up' });
    await waitFor(() => expect(go).toBeEnabled());
    fireEvent.click(go);
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByTestId('graphics-setup')).toBeInTheDocument();
  });
});

describe('the graphics card in Host › Hardware', () => {
  const gpu = { slot: card.slot, vendor: 'NVIDIA', vendorId: '0x10de', deviceId: '0x2531', class: 'VGA', driver: 'nouveau', nodes: [] };
  const intel = { ...gpu, slot: '0000:00:02.0', vendor: 'Intel', vendorId: '0x8086', driver: 'i915', nodes: ['/dev/dri/renderD128'] };
  beforeEach(() => {
    api.getHostHardware.mockResolvedValue({ cpu: { model: 'Intel N100', cores: 4, threads: 4 }, memory: { total: 16e9, swapTotal: 0 }, disks: [], gpus: [intel, gpu], sensors: { temps: [], fans: [] } });
  });

  it('shows the state at its own card and opens the same setup', async () => {
    render(<HardwarePage />);
    const foot = await screen.findByTestId('graphics-foot');
    expect(screen.getAllByTestId('graphics-foot')).toHaveLength(1);
    expect(screen.getByText('NVIDIA RTX A2000')).toBeInTheDocument();
    expect(screen.getByText('Intel graphics')).toBeInTheDocument();
    expect(within(foot).getByText('Not set up')).toBeInTheDocument();
    // Its own state stands in for the device nodes it does not have.
    expect(screen.getAllByText('For apps')).toHaveLength(1);
    fireEvent.click(within(foot).getByRole('button', { name: 'Set up… graphics card' }));
    expect(await screen.findByTestId('graphics-setup')).toBeInTheDocument();
  });

  it('names the running driver when the card is ready', async () => {
    api.getGraphics.mockResolvedValue(graphics({ state: 'ready', message: 'Apps can use the card.', canSetUp: false, driver: { running: '595.112.07', installed: '595.112.07' }, toolkit: true }));
    render(<HardwarePage />);
    expect(await screen.findByText(/NVIDIA driver 595\.112\.07/)).toBeInTheDocument();
    const foot = screen.getByTestId('graphics-foot');
    expect(foot).toHaveTextContent('Ready');
    expect(within(foot).queryByRole('button')).toBeNull();
  });

  it('shows the watts the card draws now, without what it does not report', async () => {
    api.getGraphics.mockResolvedValue(graphics({ state: 'ready', message: 'Apps can use the card.', canSetUp: false, driver: { running: '595.112.07', installed: '595.112.07' }, toolkit: true }));
    const sample = { cpu: 3, cores: [3], temp: null, load: { one: 0, five: 0, fifteen: 0 }, graphics: { use: 0, memUsed: 5e9, memTotal: 6e9, temp: null, power: 7.6, powerLimit: 70 } } as unknown as HostSample;
    act(() => useHostStore.setState({ current: sample }));
    render(<HardwarePage />);
    await screen.findByText(/NVIDIA driver 595/);
    const cards = screen.getAllByRole('region', { name: 'Graphics' });
    expect(cards[0]).not.toHaveTextContent('now');
    expect(cards[1]).toHaveTextContent('7.6 W');
    expect(cards[1]).not.toHaveTextContent('Temperature');
    expect(within(cards[1] as HTMLElement).getByRole('link', { name: 'Resources' })).toHaveAttribute('href', '/resources');
    act(() => useHostStore.setState({ current: null }));
  });
});
