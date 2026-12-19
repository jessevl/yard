/**
 * @file sharesApi.ts
 * @description SMB shares: the list with Samba's status, the folders and people an editor can pick, and create, update, delete and apply (contract: docs/api/shares.md).
 * Used by: the shares store and the Shares screen, through `@/api`.
 */
import { pb } from './client';

export type ShareLevel = 'read' | 'write';
export type ShareFlag = 'guests' | 'recycle' | 'timeMachine' | 'hidden';

interface ShareAccess {
  user: string;
  linuxName: string;
  level: ShareLevel;
  /** The state of the person's Samba user (ok, changed, pending, missing, off); they open the share only when it is ok or changed. */
  samba?: string;
}

export interface Share {
  id: string;
  name: string;
  folder: string;
  folderName: string;
  folderPath: string;
  guests: boolean;
  recycleDays: number;
  browseable: boolean;
  timeMachine: boolean;
  tmQuotaGB: number;
  access: ShareAccess[];
  paths: { windows: string; mac: string };
  /** The folder's size in bytes; null until Yard measured it. */
  sizeBytes: number | null;
  flags: ShareFlag[];
  /** Why the share is not served; empty while it is. */
  problem: string;
  /** Whether the share folder belongs to the share account: 'ok', 'needsFix' (someone else owns it, so Read and write cannot save), or '' when it does not matter. */
  permissions?: '' | 'ok' | 'needsFix';
}

/** What the server accepts to create or replace a share. */
export interface ShareInput {
  name: string;
  folder: string;
  guests: boolean;
  recycleDays: number;
  browseable: boolean;
  timeMachine: boolean;
  tmQuotaGB: number;
  access: { user: string; level: ShareLevel }[];
}

export interface SharesStatus {
  setup: { state: '' | 'settingUp' | 'ready' | 'failed'; error: string; job: string };
  host: string;
  error: string;
  discoveryError: string;
  applied: string;
  interfaces: string[];
}

interface ShareList {
  shares: Share[];
  status: SharesStatus;
}

export interface ShareFolder {
  id: string;
  name: string;
  disk: string;
  path: string;
}

export interface SharePerson {
  id: string;
  linuxName: string;
  role: 'admin' | 'member';
}

interface ShareOptions {
  folders: ShareFolder[];
  people: SharePerson[];
}

/** A saved share, with word when Samba could not be updated right away. */
interface ShareSaved {
  share: Share;
  warning?: string;
}

const BASE = '/api/yard/shares';

export async function listShares(): Promise<ShareList> {
  return pb.send<ShareList>(BASE, { method: 'GET' });
}

export async function getShareOptions(): Promise<ShareOptions> {
  return pb.send<ShareOptions>(`${BASE}/options`, { method: 'GET' });
}

export async function createShare(input: ShareInput): Promise<ShareSaved> {
  return pb.send<ShareSaved>(BASE, { method: 'POST', body: input });
}

export async function updateShare(id: string, input: ShareInput): Promise<ShareSaved> {
  return pb.send<ShareSaved>(`${BASE}/${encodeURIComponent(id)}`, { method: 'PATCH', body: input });
}

/** Deletes a share, never its files; the answer carries a warning when Samba could not be updated (the server sends 204 otherwise). */
export async function deleteShare(id: string): Promise<{ warning?: string }> {
  const answer = await pb.send<{ warning?: string } | null>(`${BASE}/${encodeURIComponent(id)}`, { method: 'DELETE' });
  return answer ?? {};
}

export async function applyShares(): Promise<{ status: SharesStatus; warning?: string }> {
  return pb.send<{ status: SharesStatus; warning?: string }>(`${BASE}/apply`, { method: 'POST' });
}

/** Gives the share's whole folder to the share account, as a job (the person chose it; nothing else re-owns existing files). */
export async function makeShareWritable(id: string): Promise<{ jobId: string }> {
  return pb.send<{ jobId: string }>(`${BASE}/${encodeURIComponent(id)}/make-writable`, { method: 'POST' });
}
