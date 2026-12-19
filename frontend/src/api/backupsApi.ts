/**
 * @file backupsApi.ts
 * @description Backups: destinations, jobs and their runs, restore points and restore, coverage, integrity checks and the recovery key (contract: docs/api/backups.md). Long work answers `202 {jobId}`; its log is followed with the jobs API. Credentials are write-only: reads never carry them.
 * Used by: the backups stores, the Backups screens, the Overview card and (through `backupsClient().recoveryKey()`) the first-run wizard, through `@/api`.
 */
import { ClientResponseError } from 'pocketbase';
import { pb } from './client';

export type DestinationKind = 'local' | 'usb' | 's3' | 'sftp' | 'azure';
/** `cancelled` is a run a person stopped. */
type RunStatus = 'running' | 'succeeded' | 'warning' | 'failed' | 'waiting' | 'cancelled';
export type JobHealth = RunStatus | 'never';
export type Consistency = 'auto' | 'dump' | 'stop' | 'live';

export interface DestinationConfig {
  path?: string;
  diskSerial?: string;
  diskLabel?: string;
  subdir?: string;
  endpoint?: string;
  bucket?: string;
  region?: string;
  prefix?: string;
  host?: string;
  port?: number;
  user?: string;
  remotePath?: string;
  /** azure: the storage account, the container, a folder inside it, another cloud's endpoint suffix, and which credential is saved (not a secret). */
  account?: string;
  container?: string;
  folder?: string;
  endpointSuffix?: string;
  /** azure: confirms that the endpoint suffix is not one of Azure's own. */
  customEndpoint?: boolean;
  auth?: 'key' | 'sas';
}

/** Secrets sent once on save; empty values keep the stored ones on an edit. */
export interface DestinationCredentials {
  accessKey?: string;
  secretKey?: string;
  privateKey?: string;
  /** azure: exactly one of the account key and the SAS token. */
  accountKey?: string;
  sasToken?: string;
}

export interface Destination {
  id: string;
  name: string;
  kind: DestinationKind;
  config: DestinationConfig;
  hasCredentials: boolean;
  ownPassword: boolean;
  initialisedAt: string;
  /** Left out by the server until the first check, so it can be missing as well as null. */
  lastCheck?: { at: string; ok: boolean; errors: number; subset: number } | null;
  /** Left out until something is stored. */
  usage?: { bytes: number; snapshots: number; at: string } | null;
  available: boolean;
  reason: string;
  jobs: number;
  address: string;
  /** Yard last found no backups there: they were deleted outside Yard. Start again makes new ones. */
  gone: boolean;
}

export interface DestinationInput {
  name: string;
  kind?: DestinationKind;
  config: DestinationConfig;
  credentials?: DestinationCredentials;
  /** Connects an existing repository made elsewhere. */
  repoPassword?: string;
}

interface RunSnapshot {
  source: string;
  id: string;
  added: number;
  total: number;
}

export interface RunView {
  id: string;
  job: string;
  destination: string;
  status: RunStatus;
  trigger: 'schedule' | 'manual' | 'catch-up' | 'pre-update';
  startedAt: string;
  finishedAt: string;
  changedBytes: number;
  totalBytes: number;
  /** Seconds. */
  duration: number;
  restorePoints: number;
  snapshots: RunSnapshot[];
  error: string;
  jobId: string;
}

export interface JobDestinationStatus {
  destination: string;
  name: string;
  last: RunView | null;
  lastSuccess: RunView | null;
  waiting: boolean;
}

export type BackupSchedule = { kind: 'daily'; time: string } | { kind: 'weekly'; time: string; weekday: number } | { kind: 'custom'; cron: string };

export interface Retention {
  daily: number;
  weekly: number;
  monthly: number;
}

export interface JobSources {
  /** `skipFiles` leaves the app's own files folders ("Drift files") out of this backup. */
  apps: { slug: string; consistency: Consistency; skipFiles?: boolean }[];
  folders: string[];
  settings: boolean;
}

export interface BackupJob {
  id: string;
  name: string;
  enabled: boolean;
  system: boolean;
  sources: JobSources;
  destinations: string[];
  schedule: BackupSchedule;
  retention: Retention;
  dumpMode: Consistency;
  status: {
    running: boolean;
    /** The jobs record of the queued or running run, to stop it with. */
    jobId?: string;
    nextRun: string;
    status: JobHealth;
    destinations: JobDestinationStatus[];
  };
}

/** What the editor sends (same body for create and update). */
export interface JobInput {
  name: string;
  enabled: boolean;
  sources: JobSources;
  destinations: string[];
  schedule: BackupSchedule;
  retention: Retention;
  dumpMode: Consistency;
}

export interface RecoveryKeyInfo {
  confirmedAt: string | null;
  cloudDestinations: number;
  warning: string;
}

export interface BackupsOverview {
  destinations: Destination[];
  jobs: BackupJob[];
  uncovered: number;
  recoveryKey: RecoveryKeyInfo;
  pendingRestore: boolean;
}

export interface BackupDisk {
  serial: string;
  label: string;
  model: string;
  mount: string;
  sizeBytes: number;
  freeBytes: number;
}

export interface RestorePoint {
  id: string;
  shortId: string;
  time: string;
  hostname: string;
  paths: string[];
  tags: string[];
  bytes: number;
  added: number;
  source: string;
  job: string;
  preUpdate: boolean;
}

export interface RestoreFile {
  name: string;
  type: string;
  path: string;
  size: number;
  mtime: string;
}

/** A Yard folder by its place on the host and its name. */
export interface FolderRef {
  path: string;
  name: string;
}

export interface CoverageItem {
  kind: 'app' | 'folder';
  ref: string;
  name: string;
  jobs: string[];
  covered: boolean;
  ignored: boolean;
  /** Apps only: the Yard folders that are the app's own files, backed up with it unless left out. */
  files?: FolderRef[];
  /** Apps only: other Yard folders the app uses; never part of its backup. */
  uses?: FolderRef[];
  /** Folders only: the app whose own files the folder holds; it is offered with that app, not on its own. */
  owner?: string;
}

export interface Coverage {
  items: CoverageItem[];
  uncovered: number;
}

export interface RecoveryKey extends RecoveryKeyInfo {
  key: string;
}

interface RestoreFilesRequest {
  destination: string;
  snapshot: string;
  paths: string[];
  /** An absolute folder; without it files go back in place and `confirm` must be "overwrite". */
  target?: string;
  confirm?: string;
}

interface RestoreAppRequest {
  destination: string;
  snapshot: string;
  app: string;
  /** The app's slug. */
  confirm: string;
}

const BASE = '/api/yard/backups';
const dest = (id: string) => `${BASE}/destinations/${encodeURIComponent(id)}`;
const job = (id: string) => `${BASE}/jobs/${encodeURIComponent(id)}`;
const point = (destination: string, snapshot: string) => `${dest(destination)}/restore-points/${encodeURIComponent(snapshot)}`;

export const getBackups = () => pb.send<BackupsOverview>(BASE, { method: 'GET' });
export const listBackupDisks = async () => (await pb.send<{ disks: BackupDisk[] }>(`${BASE}/disks`, { method: 'GET' })).disks;

export const saveDestination = (input: DestinationInput, id?: string) => pb.send<Destination>(id ? dest(id) : `${BASE}/destinations`, { method: id ? 'PUT' : 'POST', body: input });
export const testDestination = (id: string) => pb.send<{ ok: boolean }>(`${dest(id)}/test`, { method: 'POST' });
/** Makes a new, empty backup store where the destination's deleted backups were; refused while they are still there. */
export const startAgainDestination = (id: string) => pb.send<Destination>(`${dest(id)}/start-again`, { method: 'POST' });
export const removeDestination = async (id: string) => {
  await pb.send(dest(id), { method: 'DELETE' });
};
export const startCheck = (id: string, subset: number) => pb.send<{ jobId: string }>(`${dest(id)}/check`, { method: 'POST', body: { subset } });
/** A destination's stored size over time: unix seconds and bytes. */
export const getDestinationHistory = (id: string, range: '30d' | '1y' = '30d') => pb.send<{ range: string; points: [number, number][] }>(`${dest(id)}/history`, { method: 'GET', query: { range } });

export const saveJob = (input: JobInput, id?: string) => pb.send<BackupJob>(id ? job(id) : `${BASE}/jobs`, { method: id ? 'PUT' : 'POST', body: input });
export const removeJob = async (id: string) => {
  await pb.send(job(id), { method: 'DELETE' });
};
export const runJob = (id: string, destinations?: string[]) => pb.send<{ jobId: string }>(`${job(id)}/run`, { method: 'POST', body: destinations ? { destinations } : undefined });
export const listRuns = async (id: string, limit = 30) => (await pb.send<{ runs: RunView[] }>(`${job(id)}/runs`, { method: 'GET', query: { limit } })).runs;

export const listRestorePoints = async (destination: string, source?: string) =>
  (await pb.send<{ restorePoints: RestorePoint[] }>(`${dest(destination)}/restore-points`, { method: 'GET', query: source ? { source } : undefined })).restorePoints;
export const browseRestorePoint = async (destination: string, snapshot: string, dir?: string) =>
  (await pb.send<{ files: RestoreFile[] }>(`${point(destination, snapshot)}/files`, { method: 'GET', query: dir ? { dir } : undefined })).files;
export const restoreFiles = (body: RestoreFilesRequest) => pb.send<{ jobId: string }>(`${BASE}/restore/files`, { method: 'POST', body });
export const restoreApp = (body: RestoreAppRequest) => pb.send<{ jobId: string }>(`${BASE}/restore/app`, { method: 'POST', body });
/** Stages a settings restore point of this box's own backup; Yard applies it at its next start (`recoverRestart`). `confirm` is "restore settings". */
export const restoreSettings = (body: { destination: string; snapshot: string; confirm: string }) =>
  pb.send<{ restartRequired: boolean; canRestart: boolean }>(`${BASE}/restore/settings`, { method: 'POST', body });
export interface RestoreEverythingRequest {
  destination: string;
  /** The backup run (a RunView id) whose restore points are put back. */
  run: string;
  /** Sources of that run: "app:<slug>", "folder:<path>", "settings". */
  parts: string[];
  /** "restore everything". */
  confirm: string;
}
/** Puts the chosen parts of one backup run back in one job: apps, then folders, then settings. */
export const restoreEverything = (body: RestoreEverythingRequest) =>
  pb.send<{ jobId: string; restartRequired: boolean }>(`${BASE}/restore/everything`, { method: 'POST', body });

/** One file or folder of a restore point to download: by path, or with names by its real name in an app's index. */
export interface DownloadRequest {
  destination: string;
  snapshot: string;
  path: string;
  names?: boolean;
  workspace?: string;
  trash?: boolean;
}
/** A one-time link to a download: the name it is saved under, its size for one file (0 for a folder's zip). */
interface DownloadTicket {
  url: string;
  name: string;
  size: number;
  folder: boolean;
  expires: string;
}
/** Asks Yard to find the file or folder in the backup; the answer is a link that works once, for two minutes. */
export const prepareDownload = (body: DownloadRequest) => pb.send<DownloadTicket>(`${BASE}/downloads`, { method: 'POST', body });
/** Hands a download link to the browser, which saves it straight to disk and shows its own progress. Nothing is held in memory here. */
export function openDownload(url: string): void {
  const link = document.createElement('a');
  link.href = pb.buildURL(url);
  link.download = '';
  link.rel = 'noopener';
  document.body.appendChild(link);
  link.click();
  link.remove();
}

export const getCoverage = () => pb.send<Coverage>(`${BASE}/coverage`, { method: 'GET' });
export const ignoreCoverage = (kind: CoverageItem['kind'], ref: string, ignore: boolean) => pb.send<Coverage>(`${BASE}/coverage/ignored`, { method: 'PUT', body: { kind, ref, ignore } });

/** The full recovery key answer (audited on the server: ask only when the person asks to see it). */
export const getRecoveryKey = () => pb.send<RecoveryKey>(`${BASE}/recovery-key`, { method: 'GET' });
export const confirmRecoveryKey = () => pb.send<{ confirmedAt: string }>(`${BASE}/recovery-key/confirm`, { method: 'POST' });

/** The first-run wizard's view of backups: the recovery key and its confirmation. A client object so tests can replace it. */
interface BackupsClient {
  /** The recovery key with its confirmation state, or null when this server has none to show (404). */
  recoveryKey(): Promise<RecoveryKey | null>;
  /** Records that the person saved the key. */
  confirmRecoveryKey(): Promise<void>;
}

const httpBackupsClient: BackupsClient = {
  async recoveryKey() {
    try {
      return await getRecoveryKey();
    } catch (error) {
      if (error instanceof ClientResponseError && error.status === 404) return null;
      throw error;
    }
  },
  async confirmRecoveryKey() {
    await confirmRecoveryKey();
  },
};

let current: BackupsClient = httpBackupsClient;

export function backupsClient(): BackupsClient {
  return current;
}

export function setBackupsClient(client: BackupsClient): void {
  current = client;
}

/** What the first-run restore sends: the recovery key and where the settings backup is (nothing is stored by listing). */
export interface RecoverInput {
  recoveryKey: string;
  destination: DestinationInput;
}

/** The settings restore points of a destination, newest first. A wrong key is a 422. */
export const recoverList = async (input: RecoverInput) => (await pb.send<{ restorePoints: RestorePoint[] }>(`${BASE}/recover/list`, { method: 'POST', body: input })).restorePoints;
/** Restores the chosen settings backup next to the running system; it is swapped in at the next start. */
export const recoverStage = (input: RecoverInput, snapshot: string) => pb.send<{ restartRequired: boolean; canRestart: boolean }>(`${BASE}/recover/stage`, { method: 'POST', body: { ...input, snapshot } });
export const recoverRestart = () => pb.send<{ restarting: boolean }>(`${BASE}/recover/restart`, { method: 'POST' });
