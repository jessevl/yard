/**
 * @file selfUpdateApi.ts
 * @description Yard's own update (contract: docs/api/selfupdate.md): the running and the latest release, the check, the update job (the page loses its connection when Yard restarts and reads the outcome after), and the GitHub token for a private repository (sealed on the server, never returned).
 * Used by: the Yard tile on Updates, through `@/api`.
 */
import { pb } from './client';

interface YardRelease {
  version: string;
  tag: string;
  image: string;
  digest: string;
  notes: string;
  url: string;
  /** Absent when only the registry was read and it did not say when the image was made. */
  publishedAt?: string;
}

interface YardCheck {
  state: 'never' | 'ok' | 'cant_check';
  checkedAt?: string;
  latest?: YardRelease;
  /** needs_token, token_rejected, rate_limited, offline or error. */
  reason?: string;
  message?: string;
  /** The release was found but its image could not be reached with the sign-ins Yard has (an update would fail at the pull). */
  note?: string;
}

export interface YardOutcome {
  status: 'succeeded' | 'rolled_back' | 'failed';
  message: string;
  fromImage: string;
  toImage: string;
  fromVersion: string;
  toVersion: string;
  startedAt: string;
  finishedAt: string;
  steps: { at: string; text: string }[];
  jobId: string;
}

export interface YardStatus {
  version: string;
  image: string;
  canUpdate: boolean;
  cannotUpdateReason?: string;
  currentIsRelease: boolean;
  updateAvailable: boolean;
  tokenSet: boolean;
  /** The job to follow while an update runs. */
  updatingJob: string;
  check: YardCheck;
  lastOutcome: YardOutcome | null;
}

const base = '/api/yard/host/yard';

export async function getYardStatus(): Promise<YardStatus> {
  return pb.send<YardStatus>(base, { method: 'GET' });
}

export async function checkYardUpdate(): Promise<YardStatus> {
  return pb.send<YardStatus>(`${base}/check`, { method: 'POST' });
}

/** Without a version it updates to the checked release; a given version also goes back to an older one. */
export async function startYardUpdate(version?: string): Promise<{ jobId: string }> {
  return pb.send<{ jobId: string }>(`${base}/update`, { method: 'POST', body: version ? { version } : {} });
}

export async function saveYardToken(token: string): Promise<YardStatus> {
  return pb.send<YardStatus>(`${base}/token`, { method: 'PUT', body: { token } });
}

export async function clearYardToken(): Promise<YardStatus> {
  return pb.send<YardStatus>(`${base}/token`, { method: 'DELETE' });
}
