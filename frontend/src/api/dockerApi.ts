/**
 * @file dockerApi.ts
 * @description The Docker pages' details, removal and clean-up (contract: docs/api/docker-pages.md and docs/api/apps.md): a container's inspect and its actions, image, volume and network details, removing one thing, the "prunable" previews and the prunes, and the volume confirm token (typed word first, then a one-time token that the DELETE or prune spends).
 * Used by: the Docker store and the Docker pages, through `@/api`.
 */
import { pb } from './client';
import type { DockerImageRow, DockerNetworkRow, DockerVolumeRow, Mount } from './appsApi';

// Shapes shared by every clean-up

interface UsedBy {
  id: string;
  name: string;
  state: string;
  app?: string;
}

interface PruneItem {
  id: string;
  name: string;
  /** Bytes; 0 when Docker does not say (containers). */
  size: number;
  detail?: string;
}

interface PruneSkip {
  name: string;
  reason: string;
}

/** What a prune would remove right now (`GET …/prunable`), and what it leaves alone. */
export interface Prunable {
  items: PruneItem[];
  size: number;
  kept: PruneSkip[];
}

/** What a prune did. A prune answers 200 even when some items failed: read `skipped`. */
export interface PruneResult {
  removed: PruneItem[];
  skipped: PruneSkip[];
  freed: number;
}

interface Confirmation {
  token: string;
  expires: string;
}

export type PruneKind = 'containers' | 'images' | 'volumes' | 'networks';

// Containers

interface ContainerInspect {
  id: string;
  name: string;
  app?: string;
  service?: string;
  system: boolean;
  created: string;
  image: string;
  imageId: string;
  platform: string;
  command: string[];
  entrypoint: string[];
  workingDir: string;
  user: string;
  tty: boolean;
  state: { Status: string; Running: boolean; Restarting: boolean; OOMKilled: boolean; ExitCode: number; Error: string; StartedAt: string; FinishedAt: string; Health?: { Status: string; FailingStreak: number } | null };
  restartCount: number;
  restartPolicy: { Name: string; MaximumRetryCount: number };
  env: { name: string; value: string; masked?: boolean }[];
  labels: Record<string, string>;
  mounts: Mount[];
  ports: Record<string, { HostIp: string; HostPort: string }[] | null>;
  networkMode: string;
  networks: { name: string; ip: string; gateway: string; aliases: string[] | null }[];
  privileged: boolean;
  devices: string[];
  limits: { memBytes: number; cpus: number; pids: number; cpuShares: number };
}

export type ContainerAction = 'start' | 'stop' | 'restart' | 'recreate';

/** start, stop and restart answer at once; recreate is a job (`jobId`). */
interface ContainerActionResult {
  id?: string;
  name?: string;
  action?: string;
  jobId?: string;
}

const enc = encodeURIComponent;

export const getContainerInspect = (id: string) => pb.send<ContainerInspect>(`/api/yard/containers/${enc(id)}`, { method: 'GET' });
export const runContainerAction = (id: string, action: ContainerAction) => pb.send<ContainerActionResult>(`/api/yard/containers/${enc(id)}/${action}`, { method: 'POST' });
export const removeContainer = (id: string) => pb.send<{ id: string; name: string }>(`/api/yard/containers/${enc(id)}`, { method: 'DELETE' });

// Images

interface ImageDetail extends DockerImageRow {
  digests: string[];
  architecture: string;
  os: string;
  author?: string;
  registry?: string;
  source?: string;
  env: { name: string; value: string; masked?: boolean }[];
  command: string[];
  entrypoint: string[];
  workingDir: string;
  user: string;
  ports: string[];
  labels: Record<string, string>;
  layers: number;
  history: { createdBy: string; created: string; size: number }[];
  usedBy: UsedBy[];
}

export const getImageDetail = (id: string) => pb.send<ImageDetail>(`/api/yard/docker/images/${enc(id)}`, { method: 'GET' });
export const removeImage = (id: string, tag?: string) => pb.send<{ id: string; removed: string[] }>(`/api/yard/docker/images/${enc(id)}`, { method: 'DELETE', query: tag ? { tag } : {} });

// Volumes

interface VolumeDetail extends DockerVolumeRow {
  scope: string;
  project?: string;
  labels: Record<string, string>;
  options: Record<string, string>;
  usedBy: UsedBy[];
}

export const getVolumeDetail = (name: string) => pb.send<VolumeDetail>(`/api/yard/docker/volumes/${enc(name)}`, { method: 'GET' });

/** Step one of removing a volume: the typed name is checked and a one-time token comes back. */
export const confirmVolumeRemoval = (name: string, typed: string) => pb.send<Confirmation>(`/api/yard/docker/volumes/${enc(name)}/remove-confirmation`, { method: 'POST', body: { typed } });
/** Step two: the DELETE carries the token in a JSON body. */
export const removeVolume = (name: string, confirm: string) => pb.send<{ name: string; freed: number }>(`/api/yard/docker/volumes/${enc(name)}`, { method: 'DELETE', body: { confirm } });
export const confirmVolumePrune = (typed: string) => pb.send<Confirmation>('/api/yard/docker/volumes/prune-confirmation', { method: 'POST', body: { typed } });
/** `names` is the list the person reviewed; only those still prunable are removed. */
export const pruneVolumes = (names: readonly string[], confirm: string) => pb.send<PruneResult>('/api/yard/docker/volumes/prune', { method: 'POST', body: { names, confirm } });

// Networks

interface NetworkEndpoint {
  id: string;
  name: string;
  state: string;
  app?: string;
  ipv4: string;
  ipv6: string;
  mac: string;
  aliases: string[];
}

interface NetworkDetail extends DockerNetworkRow {
  created: string;
  ipv6: boolean;
  attachable: boolean;
  project?: string;
  managedBy?: string;
  labels: Record<string, string>;
  options: Record<string, string>;
  endpoints: NetworkEndpoint[];
}

export const getNetworkDetail = (id: string) => pb.send<NetworkDetail>(`/api/yard/docker/networks/${enc(id)}`, { method: 'GET' });
export const removeNetwork = (id: string) => pb.send<{ id: string; name: string }>(`/api/yard/docker/networks/${enc(id)}`, { method: 'DELETE' });

// Clean up

/** `dangling` only matters for images: true (the default) means untagged ones only. */
export const getPrunable = (kind: PruneKind, options: { dangling?: boolean } = {}) =>
  pb.send<Prunable>(`/api/yard/docker/${kind}/prunable`, { method: 'GET', query: kind === 'images' ? { dangling: String(options.dangling ?? true) } : {} });
export const pruneContainers = () => pb.send<PruneResult>('/api/yard/docker/containers/prune', { method: 'POST' });
export const pruneImages = (dangling: boolean) => pb.send<PruneResult>('/api/yard/docker/images/prune', { method: 'POST', body: { dangling } });
export const pruneNetworks = () => pb.send<PruneResult>('/api/yard/docker/networks/prune', { method: 'POST' });
export const pruneBuildCache = () => pb.send<{ freed: number }>('/api/yard/docker/builder/prune', { method: 'POST' });
