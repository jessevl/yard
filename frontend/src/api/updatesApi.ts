/**
 * @file updatesApi.ts
 * @description Update checks, the update policy, the update job, History and manual rollback (contract: docs/api/updates.md), and the routes list that tells an app's names (docs/api/network.md, read only).
 * Used by: the updates store and the app detail's updates and History parts, through `@/api`.
 */
import { pb } from './client';

export type UpdatePolicy = 'ask' | 'patch' | 'off';

export interface ImageUpdate {
  service: string;
  image: string;
  current?: string;
  latest?: string;
  available: boolean;
  /** A newer image exists, but the person chose to skip it. */
  skippedVersion?: boolean;
  newer: { patch?: string; minor?: string; major?: string };
  /** The version tag an update moves this service to (0.2.0 → 0.4.15); absent for a new build of the same tag. */
  target?: string;
  /** A newer major version, offered with its own button after reading What's new (never for the suite apps, whose target takes it). */
  major?: string;
  /** The person skipped that major version. */
  majorSkipped?: boolean;
  /** What the running image and the tag's newest image say they are (OCI version label), e.g. "2.4.1" and "2.5.0". */
  currentVersion?: string;
  latestVersion?: string;
  /** When the tag's newest image was built (RFC 3339), when its config says. */
  latestBuilt?: string;
  notes?: string;
  skipped?: string;
  error?: string;
}

export interface UpdateState {
  slug: string;
  policy: UpdatePolicy;
  /** null until the first check. */
  checkedAt: string | null;
  available: boolean;
  images: ImageUpdate[];
}

interface UpdateList {
  apps: UpdateState[];
  available: number;
}

export interface RunImage {
  service: string;
  image: string;
  imageId: string;
  digest: string;
}

export type RunResult = 'updated' | 'rolled_back' | 'rollback_failed' | 'restored' | 'failed';

export interface HistoryRun {
  id: string;
  slug: string;
  kind: 'update' | 'rollback';
  result: RunResult;
  from: RunImage[];
  to: RunImage[];
  restorePoint: string;
  healthy: boolean;
  createdBy: string;
  jobId: string;
  created: string;
  started: string;
  finished: string;
  canRollback: boolean;
}

const base = (slug: string) => `/api/yard/apps/${encodeURIComponent(slug)}`;

export async function listUpdates(): Promise<UpdateList> {
  return pb.send<UpdateList>('/api/yard/updates', { method: 'GET' });
}

/** Skips the update the app shows now (`skip: true`) or brings it back. Answers at once from the stored check. */
export async function skipUpdate(slug: string, skip: boolean): Promise<UpdateState> {
  return pb.send<UpdateState>(`${base(slug)}/skip-update`, { method: 'PUT', body: { skip } });
}

/** Checks one app (whatever its policy) or, without a slug, every app that is not `off`. Waits for the registries. */
export async function checkUpdates(slug?: string): Promise<UpdateList> {
  return pb.send<UpdateList>('/api/yard/updates/check', { method: 'POST', body: slug ? { slug } : undefined });
}

export async function getUpdateState(slug: string): Promise<UpdateState> {
  return pb.send<UpdateState>(`${base(slug)}/updates`, { method: 'GET' });
}

export async function setUpdatePolicy(slug: string, policy: UpdatePolicy): Promise<UpdateState> {
  return pb.send<UpdateState>(`${base(slug)}/update-policy`, { method: 'PUT', body: { policy } });
}

/** `major` also moves to the newer major version the check offers; without it Yard never takes a major step by itself. */
export async function startUpdate(slug: string, major = false): Promise<{ jobId: string }> {
  return pb.send<{ jobId: string }>(`${base(slug)}/update`, { method: 'POST', body: major ? { major: true } : undefined });
}

export async function getHistory(slug: string, limit = 50): Promise<HistoryRun[]> {
  return pb.send<HistoryRun[]>(`${base(slug)}/history`, { method: 'GET', query: { limit } });
}

/** restoreData also puts the app's data back to the run's pre-update backup (everything saved since is lost). */
export async function startRollback(slug: string, version: string, restoreData = false): Promise<{ jobId: string }> {
  return pb.send<{ jobId: string }>(`${base(slug)}/rollback`, { method: 'POST', body: { version, restoreData } });
}

/** The part of a route the app screens show: the name and who can reach it. */
export interface AppRoute {
  id: string;
  host: string;
  /** The name under the home domain while one is set: the address to open; `host` is then the .local fallback. Absent without a home domain. */
  domainHost?: string;
  app: string;
  target: string;
  home: boolean;
  tailnet: boolean;
  public: boolean;
  /** Plain HTTP at home; absent from older servers. */
  homeHttp?: boolean;
  forwardAuth?: boolean;
  problem: string;
}

export async function listAppRoutes(): Promise<{ yardHost: string; routes: AppRoute[] }> {
  return pb.send<{ yardHost: string; routes: AppRoute[] }>('/api/yard/routes', { method: 'GET' });
}
