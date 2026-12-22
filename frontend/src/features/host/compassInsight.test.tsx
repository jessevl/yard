/**
 * @file compassInsight.test.tsx
 * @description Host › Compass's insight against a mocked API: the tiles (no card said as "None"), the charts with the card's only when there is one, the table per function with its trend, the window picker asking for the new window, the apps by name, the processes, a model on its way with speed and time left, a failed model in plain words, the disk split, the newest version with its release notes, and Check now with what it found or why it failed.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { CompassInsight, CompassRow, CompassStatus } from '@/api';
import { useCompassInsightStore } from '@/stores/compassInsightStore';
import { useCompassStore } from '@/stores/compassStore';
import { CompassPage } from './CompassPage';
import { binned } from './compass/compassText';

const api = vi.hoisted(() => ({
  getGraphics: vi.fn(() => Promise.resolve({ state: 'none', message: '', card: null, driver: { running: '', installed: '' }, toolkit: false, canSetUp: false, job: null })),
  getCompass: vi.fn(),
  setCompassOn: vi.fn(),
  setCompassApp: vi.fn(),
  checkCompass: vi.fn(),
  updateCompass: vi.fn(),
  removeCompass: vi.fn(),
  getCompassInsight: vi.fn(),
  getCompassHistory: vi.fn(),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const GB = 1_000_000_000;

const ready: CompassStatus = {
  on: true, installed: true, state: 'ready', version: '0.2.0', device: 'cpu', gpu: { present: false, usable: false }, models: {}, tasks: 0, loading: [],
  apps: [{ id: 'lighthouse', name: 'Lighthouse', on: true, connected: true }], disk: { models: 4 * GB, cache: 20_000_000 }, update: '0.3.0',
};

function row(name: string, patch: Partial<CompassRow> = {}): CompassRow {
  return {
    name, requests: 0, ok: 0, errors: 0, cancelled: 0, rejected: 0, cached: 0, cacheHitRate: 0, items: 0, tokensIn: 0, tokensOut: 0, tokensPerSecond: 0,
    computeSeconds: 0, computeShare: 0, p50: null, p95: null, p99: null, firstP50: null, firstP95: null, waitP95: null, inFlight: 0, ...patch,
  };
}

function insight(patch: Partial<CompassInsight> = {}): CompassInsight {
  return {
    available: true, time: new Date().toISOString(), version: '0.2.0', device: 'cpu', cpus: 16, uptime: 7200, ready: true, cpu: 12.5,
    components: [
      { name: 'chat', role: 'Writing', models: ['text'], running: true, ready: true, restarts: 1, uptime: 7000, cpu: 10, threads: 8, rss: 3 * GB, weights: 2.6 * GB, working: 0.4 * GB, vram: null },
      { name: 'worker', role: 'Picture search', models: ['embed_image'], running: true, ready: true, restarts: 0, uptime: 7100, cpu: 2.5, threads: 4, rss: 0.5 * GB, weights: 0.3 * GB, working: 0.2 * GB, vram: null },
      { name: 'voice_nl', role: 'Dutch voice', models: ['voice_nl'], running: false, ready: true, asleep: true, restarts: 0, uptime: 0, cpu: null, threads: 0, rss: 0, weights: 0, working: 0, vram: null },
    ],
    memory: { rss: 3.5 * GB, weights: 2.9 * GB, working: 0.6 * GB, container: 3.6 * GB, limit: 0 },
    gpu: { present: false, devices: [] },
    window: '24h',
    totals: row('all', { requests: 120, p95: 2400, cacheHitRate: 0.25 }),
    functions: [
      row('text/summary', { requests: 80, ok: 78, errors: 2, p50: 900, p95: 2400, firstP50: 300, tokensIn: 40000, tokensOut: 6000, computeShare: 0.7, cached: 20, cacheHitRate: 0.25 }),
      row('embed', { requests: 40, ok: 40, items: 400, p50: 40, p95: 90, computeShare: 0.3 }),
      row('speak', {}),
    ],
    apps: [row('lighthouse', { label: 'Lighthouse', requests: 100, p95: 2000, computeShare: 0.8 }), row('yard', { label: 'Yard', requests: 20, computeShare: 0.2 })],
    priorities: [],
    queues: [{ name: 'chat', slots: 1, busy: 1, now: 0, later: 2 }],
    nowActive: false,
    models: [
      { id: 'text', title: 'Qwen3.5-4B', component: 'chat', state: 'download', size: 2.7 * GB, on_disk: 1.35 * GB, location: 'data', memory: 0, transfer: { stage: 'download', bytes: 1.35 * GB, total: 2.7 * GB, speed: 25_000_000, eta_s: 54 } },
      { id: 'voice', title: 'Pocket TTS', component: 'voice', state: 'failed', size: 0.3 * GB, on_disk: 0, location: '', memory: 0, error: 'checksum did not match', failed_attempts: 3 },
      { id: 'faces', title: 'YuNet', component: 'worker', state: 'ready', size: 0.04 * GB, on_disk: 0.04 * GB, location: 'shared', memory: 0.04 * GB },
    ],
    disk: { size: 500 * GB, free: 120 * GB, models: 1.39 * GB, models_shared: 0.04 * GB, cache: 15_000_000, audio: 4_000_000, usage: 200_000, tokens: 10_000 },
    update: { current: '0.2.0', latest: '0.3.0', checkedAt: new Date().toISOString(), notes: 'https://github.com/jessevl/compass/releases/tag/v0.3.0', local: false },
    ...patch,
  };
}

const now = Math.floor(Date.now() / 1000);
const history = { range: '24h', resolution: 'raw', step: 30, from: now - 3600, to: now, series: { cpu: [[now - 60, 10], [now, 12]], 'req.text:summary': [[now - 60, 3], [now, 4]] } };

beforeEach(() => {
  vi.clearAllMocks();
  useCompassStore.setState({ status: null, error: null, busy: null });
  useCompassInsightStore.setState({ insight: null, history: null, trends: null, error: null, range: '24h', window: '24h' });
  api.getCompass.mockResolvedValue(ready);
  api.getCompassHistory.mockResolvedValue(history);
});

describe('Compass insight', () => {
  it('shows the tiles, the charts and no card when there is none', async () => {
    api.getCompassInsight.mockResolvedValue(insight());
    render(<CompassPage />);
    const tiles = await screen.findByTestId('compass-tiles');
    expect(within(tiles).getByTestId('compass-no-gpu')).toHaveTextContent('None');
    expect(screen.getByTestId('compass-charts')).toBeInTheDocument();
    expect(screen.queryByTestId('compass-gpu-charts')).toBeNull();
    expect(screen.getByTestId('compass-device')).toHaveTextContent('Runs on the processor, 16 threads');
    expect(screen.getAllByText('Compass 0.2.0').length).toBeGreaterThan(0);
  });

  it('shows a voice that nothing uses as asleep, not as stopped', async () => {
    api.getCompassInsight.mockResolvedValue(insight());
    render(<CompassPage />);
    const list = await screen.findByTestId('compass-processes');
    expect(within(list).getByText('Voice, Dutch').closest('li')).toHaveTextContent('Asleep');
    expect(within(list).queryByText('Not running')).toBeNull();
  });

  it('lists each function that was asked, and asks for another window', async () => {
    api.getCompassInsight.mockResolvedValue(insight());
    render(<CompassPage />);
    const table = await screen.findByTestId('compass-functions');
    const summary = within(table).getByTestId('compass-fn-text/summary');
    expect(summary).toHaveTextContent('Summaries');
    expect(summary).toHaveTextContent('40k → 6.0k');
    expect(within(table).queryByTestId('compass-fn-speak')).toBeNull();
    expect(within(screen.getByTestId('compass-apps-usage')).getByText('Lighthouse')).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole('group', { name: 'Window' })).getByRole('button', { name: '7d' }));
    await waitFor(() => expect(api.getCompassInsight).toHaveBeenCalledWith('7d'));
  });

  it('shows a model on its way, a failed one and the disk split', async () => {
    api.getCompassInsight.mockResolvedValue(insight());
    render(<CompassPage />);
    const models = await screen.findByTestId('compass-models');
    expect(within(models).getByRole('progressbar', { name: 'Writing: Downloading, 50 percent' })).toBeInTheDocument();
    expect(within(models).getByText(/25 MB\/s · about 54 s left/)).toBeInTheDocument();
    expect(within(models).getByText(/Failed 3 times: checksum did not match/)).toBeInTheDocument();
    const storage = screen.getByRole('region', { name: 'Storage' });
    expect(within(storage).getByText('120 GB free of 500 GB on Compass\'s disk')).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Processes' })).toHaveTextContent('3.5 GB in all');
  });

  it('says the newest version with its release notes', async () => {
    api.getCompassInsight.mockResolvedValue(insight());
    render(<CompassPage />);
    const version = await screen.findByTestId('compass-version');
    expect(version).toHaveTextContent('0.3.0 is out');
    expect(screen.getByRole('link', { name: /Release notes/ })).toHaveAttribute('href', 'https://github.com/jessevl/compass/releases/tag/v0.3.0');
    expect(screen.getByRole('button', { name: 'Update to 0.3.0' })).toBeInTheDocument();
  });

  it('checks for a new release now and says what it found', async () => {
    api.getCompass.mockResolvedValue({ ...ready, update: undefined });
    api.getCompassInsight.mockResolvedValue(insight({ update: { current: '0.2.0', checkedAt: '2026-01-05T08:00:00Z', local: false } }));
    api.checkCompass.mockResolvedValue(undefined);
    render(<CompassPage />);
    const version = await screen.findByTestId('compass-version');
    await waitFor(() => expect(version).toHaveTextContent('Up to date'));
    api.getCompass.mockResolvedValue(ready);
    api.getCompassInsight.mockResolvedValue(insight());
    fireEvent.click(within(version).getByRole('button', { name: 'Check now' }));
    expect(await screen.findByRole('button', { name: 'Update to 0.3.0' })).toBeInTheDocument();
    expect(api.checkCompass).toHaveBeenCalledTimes(1);
  });

  it('never calls a failed or missing check up to date', async () => {
    api.getCompass.mockResolvedValue({ ...ready, update: undefined });
    api.getCompassInsight.mockResolvedValue(insight({ update: { current: '0.2.0', problem: 'Yard could not reach the registry.', local: false } }));
    const page = render(<CompassPage />);
    const version = await screen.findByTestId('compass-version');
    await waitFor(() => expect(version).toHaveTextContent('Could not check'));
    expect(version).toHaveTextContent('Yard could not reach the registry. Last checked not yet');
    expect(version).not.toHaveTextContent('Up to date');
    page.unmount();
    api.getCompassInsight.mockResolvedValue(insight({ update: { current: '0.2.0', local: false } }));
    render(<CompassPage />);
    await waitFor(() => expect(screen.getByTestId('compass-version')).toHaveTextContent('Not checked yet'));
  });

  it('shows the card when Compass has one', async () => {
    api.getCompass.mockResolvedValue({ ...ready, gpu: { present: true, usable: true, name: 'NVIDIA RTX A2000 12GB' } });
    api.getCompassInsight.mockResolvedValue(
      insight({
        gpu: {
          present: true,
          devices: [{ index: 0, name: 'NVIDIA RTX A2000 12GB', driver: '550.54', util: 63, mem_util: 20, vram_used: 7 * GB, vram_total: 12 * GB, power: 52, power_limit: 70, temp: 61, sm_clock: 1500, mem_clock: 6000, max_sm_clock: 2000, fan: 40, pstate: 'P2' }],
        },
      }),
    );
    render(<CompassPage />);
    expect(await screen.findByTestId('compass-gpu-charts')).toBeInTheDocument();
    expect(screen.queryByTestId('compass-no-gpu')).toBeNull();
    expect(screen.getAllByRole('region', { name: 'Graphics card' }).length).toBeGreaterThan(0);
  });
});

describe('binned', () => {
  it('averages a comb of quiet minutes into a trend and leaves empty spans out', () => {
    const points: [number, number][] = [[0, 0], [30, 1], [60, 0], [90, 1], [300, 4]];
    const { points: out, step } = binned(points, 0, 400, 4);
    expect(step).toBe(100);
    expect(out).toEqual([[50, 0.5], [350, 4]]);
  });
});
