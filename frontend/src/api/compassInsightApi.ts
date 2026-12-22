/**
 * @file compassInsightApi.ts
 * @description Host › Compass's insight (contract: docs/api/compass.md): what Compass uses and does now (its processes' CPU and memory, the card, a line per function and per app over a window, the queues, the models with their downloads, the disk and the update) and its sampled history, read like the host's.
 * Used by: the Compass page's insight store, through `@/api`.
 */
import { pb } from './client';
import type { History, MetricsRange } from './metricsApi';

export type CompassWindow = '1h' | '24h' | '7d' | 'start';

interface CompassComponent {
  /** gateway, chat, embed, worker, voice or voice_nl. */
  name: string;
  role: string;
  models: string[];
  running: boolean;
  ready: boolean;
  /** Not running, and started when it is needed (a voice). */
  asleep?: boolean;
  restarts: number;
  /** Seconds since the process started. */
  uptime: number;
  /** Share of the whole machine since the previous read, percent; null until two reads. */
  cpu: number | null;
  threads: number;
  rss: number;
  weights: number;
  working: number;
  vram: number | null;
}

/** One function's or app's line; times in milliseconds, null when nothing was measured. */
export interface CompassRow {
  name: string;
  /** An app's name. */
  label?: string;
  requests: number;
  ok: number;
  errors: number;
  cancelled: number;
  rejected: number;
  cached: number;
  cacheHitRate: number;
  items: number;
  tokensIn: number;
  tokensOut: number;
  tokensPerSecond: number;
  computeSeconds: number;
  /** 0 to 1 of all compute in the window. */
  computeShare: number;
  p50: number | null;
  p95: number | null;
  p99: number | null;
  firstP50: number | null;
  firstP95: number | null;
  waitP95: number | null;
  inFlight: number;
}

interface CompassGpuDevice {
  index: number;
  name: string;
  driver: string;
  util: number | null;
  mem_util: number | null;
  vram_used: number | null;
  vram_total: number | null;
  power: number | null;
  power_limit: number | null;
  temp: number | null;
  sm_clock: number | null;
  mem_clock: number | null;
  max_sm_clock: number | null;
  fan: number | null;
  pstate: string;
}

export interface CompassModelInfo {
  id: string;
  title: string;
  component: string;
  /** waiting, download, verify, load, ready, failed or off. */
  state: string;
  size: number;
  on_disk: number;
  /** data, shared (a read-only model folder) or empty. */
  location: string;
  memory: number;
  transfer?: { stage: string; bytes: number; total: number; speed: number; eta_s: number };
  error?: string;
  error_at?: string;
  failed_attempts?: number;
  ready_at?: string;
}

export interface CompassInsight {
  available: boolean;
  time: string;
  version?: string;
  device?: string;
  cpus?: number;
  uptime?: number;
  started?: string;
  ready: boolean;
  config?: Record<string, string | number | boolean>;
  cpu: number | null;
  components: CompassComponent[];
  memory: { rss: number; weights: number; working: number; container: number; limit: number };
  gpu: { present: boolean; error?: string; devices: CompassGpuDevice[] };
  window: CompassWindow;
  totals: CompassRow;
  functions: CompassRow[];
  apps: CompassRow[];
  priorities: CompassRow[];
  queues: { name: string; slots: number; busy: number; now: number; later: number }[];
  nowActive: boolean;
  models: CompassModelInfo[];
  disk: { size: number; free: number; models: number; models_shared: number; cache: number; audio: number; usage: number; tokens: number };
  update: { current: string; latest?: string; checkedAt?: string; /** Why the last check failed, in plain words. */ problem?: string; notes?: string; local: boolean };
}

export async function getCompassInsight(window: CompassWindow): Promise<CompassInsight> {
  return pb.send<CompassInsight>('/api/yard/compass/insight', { method: 'GET', query: { window } });
}

export async function getCompassHistory(series: readonly string[], range: MetricsRange): Promise<History> {
  return pb.send<History>('/api/yard/compass/history', { method: 'GET', query: { series: series.join(','), range } });
}
