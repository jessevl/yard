/**
 * @file compassPage.test.tsx
 * @description Settings, Compass against a mocked API: off by default with the download size, the switch sending on, the loading meters with their words, the apps with their switches and connection, a failed start said in plain words with Start again, an app that could not be connected with its reason, and Remove behind a confirmation whose box (unticked at first) decides whether the models go.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { CompassStatus } from '@/api';
import { useCompassStore } from '@/stores/compassStore';
import { CompassPage } from './CompassPage';

const api = vi.hoisted(() => ({
  getGraphics: vi.fn(() => Promise.resolve({ state: 'none', message: '', card: null, driver: { running: '', installed: '' }, toolkit: false, canSetUp: false, job: null })),
  getCompass: vi.fn(),
  setCompassOn: vi.fn(),
  setCompassApp: vi.fn(),
  checkCompass: vi.fn(),
  updateCompass: vi.fn(),
  removeCompass: vi.fn(),
  // The insight is said in compassInsight.test.tsx; here Compass does not answer yet, so the page keeps its plain cards.
  getCompassInsight: vi.fn(() => Promise.resolve({ available: false })),
  getCompassHistory: vi.fn(() => Promise.resolve({ range: '24h', resolution: 'raw', step: 30, from: 0, to: 0, series: {} })),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function status(patch: Partial<CompassStatus> = {}): CompassStatus {
  return {
    on: false, installed: false, state: 'off', version: '0.1.0', gpu: { present: false, usable: false }, models: {}, tasks: 0, loading: [],
    apps: [{ id: 'lighthouse', name: 'Lighthouse', on: true, connected: false }], disk: { models: 0, cache: 0 }, ...patch,
  };
}

const loading = status({
  on: true, installed: true, state: 'loading', device: 'cpu', models: { faces: 'YuNet', embed_text: 'e5' },
  loading: [{ name: 'text', model: 'Qwen3.5-4B', stage: 'download', progress: 0.42 }, { name: 'voice', model: 'Pocket TTS', stage: 'load', progress: 0 }],
  gpu: { present: true, name: 'NVIDIA RTX A2000 12GB', usable: false },
  apps: [
    { id: 'lighthouse', name: 'Lighthouse', on: true, connected: true, lastUsed: new Date().toISOString() },
    { id: 'drift', name: 'Drift', on: false, connected: false },
  ],
  disk: { models: 2_000_000_000, cache: 1_000_000 },
});

beforeEach(() => {
  vi.clearAllMocks();
  useCompassStore.setState({ status: null, error: null, busy: null });
  api.setCompassOn.mockResolvedValue({ job: { id: 'j1' } });
  api.removeCompass.mockResolvedValue({ job: { id: 'j2' } });
});

describe('CompassPage', () => {
  it('is off by default and switches on', async () => {
    api.getCompass.mockResolvedValue(status());
    render(<CompassPage />);
    const sw = await screen.findByRole('switch', { name: 'Compass' });
    expect(sw).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByText(/about 4.8 GB/)).toBeInTheDocument();
    expect(screen.getByText('Connects when Compass is on')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Remove/ })).toBeNull();
    fireEvent.click(sw);
    await waitFor(() => expect(api.setCompassOn).toHaveBeenCalledWith(true));
  });

  it('shows the models on their way and the apps', async () => {
    api.getCompass.mockResolvedValue(loading);
    render(<CompassPage />);
    const models = await screen.findByRole('region', { name: 'Models' });
    expect(within(models).getByText('2 of 4 ready · each feature appears as soon as its model is')).toBeInTheDocument();
    expect(within(models).getByRole('progressbar', { name: 'Writing: Downloading, 42 percent' })).toBeInTheDocument();
    expect(within(models).getByText('Loading…')).toBeInTheDocument();
    expect(screen.getByText('Getting its models')).toBeInTheDocument();
    expect(screen.getByTestId('compass-device')).toHaveTextContent('Runs on the processor');
    const apps = screen.getByRole('region', { name: 'Apps' });
    expect(within(apps).getByText('1 connected')).toBeInTheDocument();
    expect(within(apps).getByText(/^Connected · last asked/)).toBeInTheDocument();
    expect(within(apps).getByText('Off: no AI features')).toBeInTheDocument();
    api.setCompassApp.mockResolvedValue(loading);
    fireEvent.click(within(apps).getByRole('switch', { name: 'Drift' }));
    await waitFor(() => expect(api.setCompassApp).toHaveBeenCalledWith('drift', true));
  });

  it('shows how far its own image is on a first start', async () => {
    api.getCompass.mockResolvedValue(
      status({ on: true, installed: true, state: 'starting', job: { id: 'j1', kind: 'compass.on' }, download: { stage: 'download', done: 1_850_000_000, total: 2_000_000_000, speed: 25_000_000, left: 6 } }),
    );
    render(<CompassPage />);
    const card = await screen.findByRole('region', { name: "Compass's download" });
    const bar = within(card).getByRole('progressbar', { name: 'Downloading Compass, 93 percent' });
    // Nearly done is good news, not a disk running full.
    expect(bar).toHaveAttribute('data-level', 'normal');
    expect(within(card).getByText(/1\.9 GB of 2 GB · 25 MB\/s · about 6 s left/)).toBeInTheDocument();
    expect(within(card).getByText('Its models follow, about 4.8 GB')).toBeInTheDocument();
    expect(screen.getByText('Downloading')).toBeInTheDocument();
  });

  it('keeps its state while the image for an update or the card arrives', async () => {
    api.getCompass.mockResolvedValue(status({ ...loading, state: 'ready', loading: [], job: { id: 'j1', kind: 'compass.update' }, download: { stage: 'unpack', done: 500_000_000, total: 2_000_000_000 } }));
    render(<CompassPage />);
    const card = await screen.findByRole('region', { name: "Compass's download" });
    expect(within(card).getByRole('progressbar', { name: 'Unpacking Compass, 25 percent' })).toBeInTheDocument();
    expect(within(card).getByText('Compass keeps answering until this is done')).toBeInTheDocument();
    expect(screen.getByText('Ready')).toBeInTheDocument();
  });

  it('runs on the card when Docker can use it', async () => {
    api.getCompass.mockResolvedValue(status({ ...loading, state: 'ready', loading: [], gpu: { present: true, name: 'NVIDIA RTX A2000 12GB', usable: true }, tasks: 13 }));
    render(<CompassPage />);
    expect(await screen.findByTestId('compass-device')).toHaveTextContent('Runs on the NVIDIA RTX A2000 12GB');
    expect(screen.queryByTestId('row-graphics')).toBeNull();
    expect(screen.getByText('Ready')).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Models' })).toBeNull();
  });

  it('removes, keeping the models unless the box is ticked', async () => {
    api.getCompass.mockResolvedValue(status({ ...loading, update: '0.2.0' }));
    render(<CompassPage />);
    expect(await screen.findByRole('button', { name: 'Update to 0.2.0' })).toBeInTheDocument();
    // The danger zone's row opens in place: what goes, and the box that also deletes the models.
    fireEvent.click(screen.getByRole('button', { name: /^Remove Compass/ }));
    const row = screen.getByRole('group', { name: 'Remove Compass' });
    const box = within(row).getByRole('checkbox', { name: /Also delete the downloaded models \(2 GB\)/ });
    expect(box).not.toBeChecked();
    fireEvent.click(within(row).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(api.removeCompass).toHaveBeenCalledWith(false));
  });

  it('deletes the models when the box is ticked', async () => {
    api.getCompass.mockResolvedValue(loading);
    render(<CompassPage />);
    fireEvent.click(await screen.findByRole('button', { name: /^Remove Compass/ }));
    const row = screen.getByRole('group', { name: 'Remove Compass' });
    fireEvent.click(within(row).getByRole('checkbox', { name: /Also delete the downloaded models/ }));
    fireEvent.click(within(row).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(api.removeCompass).toHaveBeenCalledWith(true));
  });

  it('says why the last start failed, with Start again', async () => {
    const problem = "Compass's image could not be downloaded: it may not be published yet, or this server cannot reach the registry.";
    api.getCompass.mockResolvedValue(status({ ...loading, state: 'stopped', loading: [], error: problem }));
    render(<CompassPage />);
    expect(await screen.findByTestId('compass-error')).toHaveTextContent(problem);
    expect(screen.getByText('Not running')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Start again' }));
    await waitFor(() => expect(api.setCompassOn).toHaveBeenCalledWith(true));
  });

  it('says why an app could not be connected', async () => {
    const problem = 'Its compose file lists its networks in a way Yard cannot change safely, so it cannot reach Compass.';
    api.getCompass.mockResolvedValue(status({ ...loading, apps: [{ id: 'lighthouse', name: 'Lighthouse', on: true, connected: false, problem }] }));
    render(<CompassPage />);
    const apps = await screen.findByRole('region', { name: 'Apps' });
    expect(within(apps).getByText(`Not connected. ${problem}`)).toBeInTheDocument();
  });
});
