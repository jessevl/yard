/**
 * @file metricsApi.ts
 * @description The host and container metrics, their history and the storage summary (contract: docs/api/metrics.md). Units are bytes, bytes per second, percent (0–100), °C and seconds.
 * Used by: the host and apps stores and the Resources page, through `@/api`.
 */
import { pb } from './client';

export interface HostSummary {
  hostname: string;
  os: string;
  kernel: string;
  docker: string;
  cpu: { model: string; cores: number; threads: number };
  memTotal: number;
  uptime: number;
  interface: string;
  /** Link speed in Mb/s; 0 when unknown. */
  speed: number;
  exampleBox: boolean;
}

interface NetRate {
  name: string;
  speed: number;
  rx: number;
  tx: number;
}

interface Sensor {
  chip: string;
  label: string;
  value: number;
}

export interface HostSample {
  time: string;
  cpu: number;
  cores: number[];
  temp: number | null;
  load: { one: number; five: number; fifteen: number };
  mem: { total: number; used: number; apps: number; system: number; cache: number; available: number; swapTotal: number; swapUsed: number };
  net: NetRate;
  interfaces: NetRate[];
  disks: { name: string; read: number; write: number; busy: number }[];
  temps: Sensor[];
  fans: Sensor[];
  uptime: number;
  /** The NVIDIA card now; null without one that runs. A value the card does not report is null. */
  graphics: GraphicsUse | null;
}

export interface GraphicsUse {
  use: number | null;
  memUsed: number | null;
  memTotal: number | null;
  temp: number | null;
  power: number | null;
  powerLimit: number | null;
}

export interface ContainerSample {
  id: string;
  name: string;
  project: string;
  service: string;
  time: string;
  cpu: number;
  mem: number;
  memLimit: number;
  netRx: number;
  netTx: number;
  pids: number;
}

export type MetricsRange = '1h' | '24h' | '7d' | '30d' | '1y';

/** A point: unix seconds and the average over its step. */
export type Point = readonly [number, number];

export interface History {
  range: MetricsRange;
  resolution: string;
  step: number;
  from: number;
  to: number;
  series: Record<string, Point[]>;
}

export interface Filesystem {
  mount: string;
  device: string;
  fsType: string;
  size: number;
  used: number;
  free: number;
  disk?: string;
  model?: string;
  label?: string;
}

export interface StorageSummary {
  filesystems: Filesystem[];
  total: { size: number; used: number; free: number };
  growthPerDay: number | null;
  fullInDays: number | null;
  fullInMonths: number | null;
}

export async function getHostSummary(): Promise<HostSummary> {
  return pb.send<HostSummary>('/api/yard/host/summary', { method: 'GET' });
}

export async function getHostCurrent(): Promise<HostSample> {
  return pb.send<HostSample>('/api/yard/metrics/host/current', { method: 'GET' });
}


export async function getHostHistory(series: readonly string[], range: MetricsRange): Promise<History> {
  return pb.send<History>('/api/yard/metrics/host', { method: 'GET', query: { series: series.join(','), range } });
}

/** A compose project's containers summed, including the ones an update replaced. */
export async function getProjectHistory(project: string, series: readonly string[], range: MetricsRange): Promise<History> {
  return pb.send<History>(`/api/yard/metrics/projects/${encodeURIComponent(project)}`, { method: 'GET', query: { series: series.join(','), range } });
}

export async function getStorageSummary(): Promise<StorageSummary> {
  return pb.send<StorageSummary>('/api/yard/storage/summary', { method: 'GET' });
}

/** One container's history; `id` is the full ID or at least 12 hex characters. */
export async function getContainerHistory(id: string, series: readonly string[], range: MetricsRange): Promise<History> {
  return pb.send<History>(`/api/yard/metrics/containers/${encodeURIComponent(id)}`, { method: 'GET', query: { series: series.join(','), range } });
}
