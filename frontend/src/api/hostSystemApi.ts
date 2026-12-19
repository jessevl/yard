/**
 * @file hostSystemApi.ts
 * @description Host care (contract: docs/api/host.md): system settings (name, time zone, network time, language), hardware, services and their restart, the journal (a page, and followed live over server-sent events), power (restart, shut down, the scheduled restart), and the network as the host has it (read only).
 * Used by: the Host pages and the Network page's Interfaces tab, through `@/api`.
 */
import { pb } from './client';
import { SseParser } from './logStream';
import type { HostJobStarted } from './hostUpdatesApi';

export interface HostSystem {
  hostname: string;
  prettyName: string;
  timezone: string;
  timezones: string[];
  ntp: { available: boolean; enabled: boolean; synchronized: boolean };
  locale: string;
  locales: string[];
  /** Set when the change stands but a follow-up (avahi, the `.local` name) failed. */
  warning?: string;
}

export type HostSystemPatch = Partial<{ hostname: string; prettyName: string; timezone: string; ntp: boolean; locale: string }>;

export interface HostHardware {
  cpu: { model: string; cores: number; threads: number };
  memory: { total: number; swapTotal: number };
  disks: { name: string; path: string; model: string; serial: string; size: number; kind: string }[];
  gpus: { slot: string; vendor: string; vendorId: string; deviceId: string; class: string; driver: string; nodes: string[] }[];
  sensors: { temps: { chip: string; label: string; value: number }[]; fans: { chip: string; label: string; value: number }[] };
}

export interface HostService {
  unit: string;
  name: string;
  purpose: string;
  description: string;
  state: string;
  sub: string;
  enabled: boolean;
  restartWarning?: string;
}

export type LogLevel = 'error' | 'warning' | 'notice' | 'info' | 'debug';

export interface JournalEntry {
  cursor: string;
  time: string;
  unit: string;
  identifier: string;
  pid: number;
  priority: number;
  level: LogLevel;
  message: string;
  boot: string;
}

/** How far back a search looks: the server defaults to the last 24 hours. */
export type JournalRange = '24h' | '7d' | '30d' | 'all';

export interface JournalQuery {
  unit?: string;
  q?: string;
  range?: JournalRange;
  regex?: boolean;
  boot?: boolean;
  limit?: number;
  cursor?: string;
}

interface JournalPage {
  entries: JournalEntry[];
  next: string;
}

export interface PowerSchedule {
  enabled: boolean;
  time: string;
  /** Weekdays 0 (Sunday) to 6; empty means every day. */
  days: number[];
  lastRun: string;
}

export interface HostPower {
  schedule: PowerSchedule;
  /** What a restart now would cut off, as `kind resource`. */
  busy: string[];
  pending: { at: string; reason: string; action: string; containers: string[] } | null;
}

export interface NetInterface {
  name: string;
  kind: 'ethernet' | 'wifi' | 'bridge' | 'tailscale' | 'loopback';
  state: string;
  mac: string;
  mtu: number;
  speedMbps: number;
  addresses: string[];
  default: boolean;
  config: { source: string; method: 'dhcp' | 'static' | 'mixed' | 'unknown'; file: string; addresses: string[]; gateway: string; dns: string[] } | null;
}

export interface HostNetwork {
  readOnly: boolean;
  interfaces: NetInterface[];
  dns: string[];
  dnsSource: string;
  defaultRoutes: { family: string; gateway: string; interface: string }[];
}

export interface ListeningPort {
  protocol: 'tcp' | 'udp';
  address: string;
  port: number;
  public: boolean;
  pid?: number;
  process?: string;
  container?: string;
  app?: string;
}

export async function getHostSystem(): Promise<HostSystem> {
  return pb.send<HostSystem>('/api/yard/host/system', { method: 'GET' });
}

export async function saveHostSystem(patch: HostSystemPatch): Promise<HostSystem> {
  return pb.send<HostSystem>('/api/yard/host/system', { method: 'PUT', body: patch });
}

export async function getHostHardware(): Promise<HostHardware> {
  return pb.send<HostHardware>('/api/yard/host/hardware', { method: 'GET' });
}

export async function listHostServices(): Promise<HostService[]> {
  return pb.send<HostService[]>('/api/yard/host/services', { method: 'GET' });
}

/** `confirm` is required for a service with a restart warning (Docker). */
export async function restartHostService(unit: string, confirm: boolean): Promise<HostService> {
  return pb.send<HostService>(`/api/yard/host/services/${encodeURIComponent(unit)}/restart`, { method: 'POST', body: confirm ? { confirm: true } : {} });
}

export async function getJournal(query: JournalQuery = {}): Promise<JournalPage> {
  const params: Record<string, string | number | boolean> = {};
  if (query.unit) params.unit = query.unit;
  if (query.q) params.q = query.q;
  if (query.q && query.regex) params.regex = true;
  if (query.q && query.range) params.range = query.range;
  if (query.boot) params.boot = true;
  if (query.limit) params.limit = query.limit;
  if (query.cursor) params.cursor = query.cursor;
  return pb.send<JournalPage>('/api/yard/host/logs', { method: 'GET', query: params });
}

/** Follows the journal from now. The server closes the stream after 15 minutes; the caller opens it again on `onEnd`. */
export function followJournal(query: Pick<JournalQuery, 'unit' | 'q' | 'regex' | 'boot'>, handlers: { onEntry: (entry: JournalEntry) => void; onEnd: (status: number) => void }): () => void {
  const controller = new AbortController();
  const params = new URLSearchParams();
  if (query.unit) params.set('unit', query.unit);
  if (query.q) params.set('q', query.q);
  if (query.q && query.regex) params.set('regex', 'true');
  if (query.boot) params.set('boot', 'true');
  const url = pb.buildURL(`/api/yard/host/logs/stream${params.size ? `?${params}` : ''}`);
  const run = async () => {
    const response = await fetch(url, { headers: { Authorization: pb.authStore.token, Accept: 'text/event-stream' }, signal: controller.signal });
    if (!response.ok || !response.body) {
      handlers.onEnd(response.status);
      return;
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    const parser = new SseParser();
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      for (const event of parser.push(value)) {
        if (event.event !== 'log') continue;
        try {
          handlers.onEntry(JSON.parse(event.data) as JournalEntry);
        } catch {
          // A line that is not JSON is skipped.
        }
      }
    }
    handlers.onEnd(0);
  };
  run().catch(() => {
    if (!controller.signal.aborted) handlers.onEnd(0);
  });
  return () => controller.abort();
}

export async function getHostPower(): Promise<HostPower> {
  return pb.send<HostPower>('/api/yard/host/power', { method: 'GET' });
}

/** `confirm` is the server's name, typed by the person. */
export async function powerAction(action: 'restart' | 'shutdown', confirm: string): Promise<HostJobStarted> {
  return pb.send<HostJobStarted>(`/api/yard/host/power/${action}`, { method: 'POST', body: { confirm } });
}

export async function savePowerSchedule(schedule: Pick<PowerSchedule, 'enabled' | 'time' | 'days'>): Promise<HostPower> {
  return pb.send<HostPower>('/api/yard/host/power/schedule', { method: 'PUT', body: schedule });
}

export async function getHostNetwork(): Promise<HostNetwork> {
  return pb.send<HostNetwork>('/api/yard/host/network', { method: 'GET' });
}

export async function listPorts(): Promise<ListeningPort[]> {
  return pb.send<ListeningPort[]>('/api/yard/host/ports', { method: 'GET' });
}
