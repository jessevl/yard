/**
 * @file namesApi.ts
 * @description Restore by name (contract: docs/api/backups.md): whether a restore point has its files' real names, the folders and files in it, a download of a file or a folder, and the restore job into a folder.
 * Used by: the restore names store and the restore screens, through `@/api`.
 */
import { pb } from './client';

interface NameWorkspace {
  id: string;
  name: string;
  written?: string;
  files: number;
  bytes: number;
  damaged?: number;
}

/** Whether chosen files can go straight back into the app; absent when the app cannot take them at all. */
export interface IntoAppAnswer {
  available: boolean;
  /** One plain sentence when it is shown but cannot be used yet ("Start Drift first."). */
  reason?: string;
}

export interface NamesAnswer {
  available: boolean;
  intoApp?: IntoAppAnswer;
  /** One plain sentence when the app publishes names but this restore point has none. */
  reason?: string;
  workspaces: NameWorkspace[];
}

type NameKind = 'file' | 'dir' | 'native';

export interface NameEntry {
  name: string;
  kind: NameKind;
  path: string;
  size: number;
  /** Files under a folder. */
  files?: number;
  modified?: string;
  note?: string;
  /** False for pages and task lists (no stored file) and for entries that cannot be read back safely. */
  restorable: boolean;
}

interface NamesList {
  entries: NameEntry[];
  total: number;
  truncated: boolean;
}

interface NamesQuery {
  workspace: string;
  dir?: string;
  trash?: boolean;
}

interface RestoreNamesRequest {
  destination: string;
  snapshot: string;
  workspace: string;
  paths: string[];
  trash?: boolean;
  target: string;
  /** The app's name, for the job's log lines. */
  appName?: string;
}

interface RestoreIntoAppRequest {
  destination: string;
  snapshot: string;
  workspace: string;
  paths: string[];
  trash?: boolean;
}

const point = (destination: string, snapshot: string) => `/api/yard/backups/destinations/${encodeURIComponent(destination)}/restore-points/${encodeURIComponent(snapshot)}/names`;

export const getNames = (destination: string, snapshot: string) => pb.send<NamesAnswer>(point(destination, snapshot), { method: 'GET' });

export const listNames = (destination: string, snapshot: string, q: NamesQuery) =>
  pb.send<NamesList>(`${point(destination, snapshot)}/list`, { method: 'GET', query: { workspace: q.workspace, dir: q.dir ?? '', trash: q.trash ? '1' : '0' } });

export const restoreNames = (body: RestoreNamesRequest) => pb.send<{ jobId: string }>('/api/yard/backups/restore/names', { method: 'POST', body });

/** Puts the chosen files straight back into the app they came from. */
export const restoreIntoApp = (body: RestoreIntoAppRequest) => pb.send<{ jobId: string }>('/api/yard/backups/restore/names/into-app', { method: 'POST', body });
