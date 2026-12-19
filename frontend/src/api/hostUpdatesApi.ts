/**
 * @file hostUpdatesApi.ts
 * @description Host updates (contract: docs/api/host-updates.md): the stored apt state, check and install jobs, the schedule and settings, the restart that needs the typed word, and the Docker engine update that survives Yard restarting.
 * Used by: the host updates store, through `@/api`.
 */
import { pb } from './client';

export interface HostPackage {
  name: string;
  /** Empty for a package that is new (a newer kernel installs beside the old one). */
  old: string;
  new: string;
  security: boolean;
  origins: string[];
  arch: string;
}

interface HostSchedule {
  mode: 'off' | 'nightly';
  /** HH:MM in the server's time zone. */
  time: string;
  /** One-off install (RFC 3339), or null. */
  at: string | null;
}

export interface HostUpdateSettings {
  autoRestart: boolean;
  unattended: boolean;
  schedule: HostSchedule;
}

export type DockerStep = 'planned' | 'apps-stopped' | 'unheld' | 'upgraded' | 'held' | 'engine-up' | 'apps-started' | 'verified';

export interface DockerRun {
  id: string;
  status: 'running' | 'succeeded' | 'failed';
  step: DockerStep | '';
  fromVersion: string;
  toVersion: string;
  error: string;
  apps: string[];
  results: { slug: string; ok: boolean }[];
  attempts: number;
  startedAt: string;
  finishedAt: string;
}

export interface DockerUpdateState {
  installed: boolean;
  version: string;
  pending: HostPackage[];
  available: boolean;
  last: DockerRun | null;
}

export interface HostUpdates {
  checkedAt: string | null;
  checkError: string;
  packages: HostPackage[];
  removals: string[];
  counts: { total: number; security: number; regular: number };
  restart: { required: boolean; reasons: string[]; kernel: { running: string; newest: string } };
  settings: HostUpdateSettings;
  unattended: { enabled: boolean; installed: boolean; confCurrent: boolean };
  docker: DockerUpdateState;
  busy: boolean;
}

export interface HostJobStarted {
  jobId: string;
  kind: string;
  resource: string;
}

export type HostSettingsPatch = { autoRestart?: boolean; unattended?: boolean; schedule?: { mode?: 'off' | 'nightly'; time?: string } };

const base = '/api/yard/host/updates';

export async function getHostUpdates(): Promise<HostUpdates> {
  return pb.send<HostUpdates>(base, { method: 'GET' });
}

export async function checkHostUpdates(): Promise<HostJobStarted> {
  return pb.send<HostJobStarted>(`${base}/check`, { method: 'POST' });
}

export async function installHostUpdates(): Promise<HostJobStarted> {
  return pb.send<HostJobStarted>(`${base}/install`, { method: 'POST' });
}

/** `at` is an RFC 3339 time for one install, or null to clear it. */
export async function scheduleHostInstall(at: string | null): Promise<HostUpdateSettings> {
  return pb.send<HostUpdateSettings>(`${base}/schedule`, { method: 'POST', body: { at } });
}

export async function saveHostUpdateSettings(patch: HostSettingsPatch): Promise<{ settings: HostUpdateSettings; jobId?: string }> {
  return pb.send<{ settings: HostUpdateSettings; jobId?: string }>(`${base}/settings`, { method: 'PUT', body: patch });
}

/** `confirm` must be the word `restart`; the dialog makes the person type it. */
export async function restartHost(confirm: string, warnShares: boolean): Promise<HostJobStarted> {
  return pb.send<HostJobStarted>(`${base}/restart`, { method: 'POST', body: { confirm, warnShares } });
}

export async function getDockerUpdate(): Promise<DockerUpdateState> {
  return pb.send<DockerUpdateState>(`${base}/docker`, { method: 'GET' });
}

export async function startDockerUpdate(): Promise<HostJobStarted> {
  return pb.send<HostJobStarted>(`${base}/docker/update`, { method: 'POST' });
}
