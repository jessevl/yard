/**
 * @file appsApi.ts
 * @description Apps as Yard sees them (read-only, derived from Docker), their recent logs, and the Docker pages (contract: docs/api/apps.md).
 * Used by: the apps and docker stores and the logs view, through `@/api`.
 */
import { pb } from './client';

/** An app's worst container condition. */
export type AppState = 'failed' | 'unhealthy' | 'restarting' | 'updating' | 'deploying' | 'removing' | 'running' | 'stopped' | 'waiting';

interface Usage {
  cpuPercent: number;
  memBytes: number;
}

export interface Port {
  private: number;
  /** Absent when the port is only exposed. */
  public?: number;
  proto: string;
  /** Published on 127.0.0.1 or ::1 only: other machines cannot reach it. */
  loopback?: boolean;
}

export interface Mount {
  type: string;
  name?: string;
  source: string;
  destination: string;
  rw: boolean;
}

export interface Container {
  id: string;
  name: string;
  service: string;
  image: string;
  condition: AppState;
  state: string;
  status: string;
  health: string;
  exitCode: number;
  oomKilled: boolean;
  restartCount: number;
  created: string;
  startedAt?: string;
  finishedAt?: string;
  ports: Port[];
  memLimit?: number;
  usage: Usage | null;
  mounts?: Mount[];
  networks?: string[];
  /** Container paths the service's yard.files label names; absent for an app without the label. */
  files?: string[];
}

export interface App {
  slug: string;
  name: string;
  managed: boolean;
  kind: 'compose' | 'container';
  project?: string;
  workingDir?: string;
  configFiles?: string[];
  adoptable: boolean;
  state: AppState;
  /** The disks a waiting app needs mounted before it can start; set only while `state` is 'waiting'. */
  waitingFor?: string[];
  containers: Container[];
  healthy: number;
  usage: Usage | null;
  webPort?: number;
  version: string;
  image: string;
  hostNetwork: boolean;
  gpu: boolean;
  icon: { initials: string; hue: string; image?: string; /** A Lucide icon the person chose in Settings. */ glyph?: string };
  /** How Yard got the app; absent for an app only Docker knows. */
  source?: 'compose' | 'single' | 'adopted';
  /** From the app's record (docs/api/apps.md). */
  pinned?: boolean;
  /** The last deploy, from the app's record. */
  deployState?: 'deploying' | 'deployed' | 'failed' | 'removing';
  /** A rollback holds the app on older images; its version is the one it was rolled back to. */
  rolledBack?: boolean;
  /** The latest registry check found a newer image. */
  updateAvailable?: boolean;
  /** An unmanaged app the person chose to leave alone. */
  ignored?: boolean;
}

interface AppCounts {
  all: number;
  running: number;
  attention: number;
  stopped: number;
  updates: number;
  unmanaged: number;
}

export interface AppList {
  apps: App[];
  system: Container[];
  counts: AppCounts;
  totals: { containers: number; cpuPercent: number; memBytes: number };
}

/** What `apps/<slug>` sends: the fresh app, or word that it is gone. */
export type AppMessage = App | { slug: string; removed: true };

export interface LogLine {
  time: string;
  stream: 'stdout' | 'stderr';
  text: string;
  container: string;
  service: string;
}

export async function listApps(): Promise<AppList> {
  return pb.send<AppList>('/api/yard/apps', { method: 'GET' });
}

export async function getApp(slug: string): Promise<App> {
  return pb.send<App>(`/api/yard/apps/${encodeURIComponent(slug)}`, { method: 'GET' });
}

export async function getAppLogs(slug: string, options: { service?: string; tail?: number } = {}): Promise<LogLine[]> {
  const query: Record<string, string | number> = { tail: options.tail ?? 200 };
  if (options.service) query.service = options.service;
  return pb.send<LogLine[]>(`/api/yard/apps/${encodeURIComponent(slug)}/logs`, { method: 'GET', query });
}

// Docker pages

export interface DockerContainerRow {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  health: string;
  created: string;
  ports: Port[];
  app?: string;
  managed: boolean;
  system: boolean;
  removable: boolean;
  blocked?: string;
}

export interface DockerImageRow {
  id: string;
  tags: string[];
  size: number;
  created: string;
  containers: number;
  apps: string[];
  inUse: boolean;
  dangling: boolean;
  /** Apps whose latest update can be rolled back to this image. */
  rollbackFor: string[];
  removable: boolean;
  blocked?: string;
}

export interface DockerVolumeRow {
  name: string;
  driver: string;
  mountpoint: string;
  created: string;
  size: number;
  containers: string[];
  apps: string[];
  inUse: boolean;
  anonymous: boolean;
  removable: boolean;
  blocked?: string;
}

export interface DockerNetworkRow {
  id: string;
  name: string;
  driver: string;
  scope: string;
  subnet: string;
  gateway: string;
  internal: boolean;
  builtin: boolean;
  containers: string[];
  apps: string[];
  inUse: boolean;
  removable: boolean;
  blocked?: string;
}

export interface DockerPages {
  containers: { containers: DockerContainerRow[]; counts: { total: number; running: number; restarting: number; stopped: number } };
  images: { images: DockerImageRow[]; counts: { total: number; inUse: number; unused: number; dangling: number; size: number; reclaimable: number } };
  volumes: { volumes: DockerVolumeRow[]; counts: { total: number; inUse: number; unused: number; size: number; reclaimable: number } };
  networks: { networks: DockerNetworkRow[]; counts: { total: number; inUse: number; unused: number } };
}

export type DockerKind = keyof DockerPages;

export interface DFRow {
  count: number;
  active: number;
  size: number;
  reclaimable: number;
}

export interface DockerDF {
  images: DFRow;
  containers: DFRow;
  volumes: DFRow;
  buildCache: DFRow;
  total: number;
}

export async function getDockerPage<K extends DockerKind>(kind: K): Promise<DockerPages[K]> {
  return pb.send<DockerPages[K]>(`/api/yard/docker/${kind}`, { method: 'GET' });
}

export async function getDockerDF(): Promise<DockerDF> {
  return pb.send<DockerDF>('/api/yard/docker/df', { method: 'GET' });
}

/** Leaves an unmanaged app alone: it moves out of the banner. Nothing runs on the host. */
export async function ignoreApp(slug: string): Promise<void> {
  await pb.send(`/api/yard/apps/${encodeURIComponent(slug)}/ignore`, { method: 'POST' });
}

/** Brings an ignored app back to the banner. */
export async function unignoreApp(slug: string): Promise<void> {
  await pb.send(`/api/yard/apps/${encodeURIComponent(slug)}/ignore`, { method: 'DELETE' });
}

/** Chooses the app's picture: a Lucide icon name and a hue; both empty puts the monogram back. Answers with the app. */
export async function setAppIcon(slug: string, glyph: string, hue: string): Promise<App> {
  return pb.send<App>(`/api/yard/apps/${encodeURIComponent(slug)}/icon`, { method: 'PUT', body: { glyph, hue } });
}
