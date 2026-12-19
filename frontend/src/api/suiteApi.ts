/**
 * @file suiteApi.ts
 * @description The suite section: Harbour, Drift, Lighthouse and Reel as Yard bundles them, installing one, the one-time link that finishes its setup, a fresh link, and Lighthouse's admin password reset (contract: docs/api/suite.md).
 * Used by: the suite store and the suite screens, through `@/api`.
 */
import { pb } from './client';

/** The suite apps Yard bundles, in the order it offers them: the one list the screens check an id against. */
const SUITE_IDS = ['harbour', 'drift', 'lighthouse', 'reel'] as const;

export type SuiteId = (typeof SUITE_IDS)[number];

export const isSuiteId = (id: string): id is SuiteId => (SUITE_IDS as readonly string[]).includes(id);

/** `none` has nothing to show, `pending` is queued or running, `ready` has a link to open, `expired` can ask for a fresh one, `spent` means the admin has a password. */
type ClaimState = 'none' | 'pending' | 'ready' | 'expired' | 'failed' | 'spent';

export interface SuiteApp {
  id: SuiteId;
  name: string;
  summary: string;
  version: string;
  image: string;
  port: number;
  installed: boolean;
  state: string;
  claim: ClaimState;
  /** True for an app that runs on PocketBase and so has a database admin switch. */
  dbAdminAvailable: boolean;
  /** Whether PocketBase's dashboard is on at /_/ (home and tailnet clients only). */
  dbAdmin: boolean;
  /** True when Yard manages the app's accounts: then the database admin is its own account with a password Yard makes. */
  managed?: boolean;
  /** True for an app that can show Yard folders read-only (Drift). */
  linkedAvailable?: boolean;
  /** Where the app's state and files live, or would go for a new install; files is null when they sit together. */
  placement?: Placement;
}

interface PlacementDisk {
  serial: string;
  name: string;
}

export interface Placement {
  state: PlacementDisk | null;
  files: PlacementDisk | null;
  /** True for an installed app whose files still sit inside its ./data: Yard can move them. */
  filesInState?: boolean;
}

/** Where an install puts the app's bulk files: the disk Yard would pick (nothing set), one Files disk by serial, or with the databases. */
export interface FilesChoice {
  filesDisk?: string;
  keepFilesWithState?: boolean;
}

interface SuiteAnswers {
  household: { name: string; timeZone: string };
  admin: { name: string; email: string };
}

export interface ClaimLink {
  url: string;
  expiresAt: string;
}

interface SuiteInstall {
  app: { slug: string };
  jobs: { deploy: string; claim: string };
}

const BASE = '/api/yard/suite';

export async function listSuite(): Promise<SuiteApp[]> {
  return (await pb.send<{ apps: SuiteApp[] }>(BASE, { method: 'GET' })).apps;
}

export async function installSuiteApp(id: SuiteId, answers: SuiteAnswers, files: FilesChoice = {}): Promise<SuiteInstall> {
  return pb.send<SuiteInstall>(`${BASE}/${id}/install`, { method: 'POST', body: { ...answers, ...files } });
}

/** The held link, or null when there is none (never claimed, expired, or Yard restarted). */
export async function getClaimLink(id: SuiteId): Promise<ClaimLink | null> {
  try {
    return await pb.send<ClaimLink>(`${BASE}/${id}/claim`, { method: 'GET' });
  } catch (error) {
    if (typeof error === 'object' && error !== null && 'status' in error && error.status === 404) return null;
    throw error;
  }
}

/** Asks the app for a fresh setup link; the claim job runs and the link shows up through getClaimLink. Rejects with a 409 once the app is set up. Returns the job's id. */
export async function refreshSuiteClaim(id: SuiteId): Promise<string> {
  return (await pb.send<{ job: { id: string } }>(`${BASE}/${id}/claim`, { method: 'POST' })).job.id;
}

/** Sets a new admin password through the app's environment; the value is sent once and never read back. Returns the job's id. */
export async function resetSuitePassword(id: SuiteId, password: string): Promise<string> {
  return (await pb.send<{ job: { id: string } }>(`${BASE}/${id}/reset-password`, { method: 'POST', body: { password } })).job.id;
}

/** Switches PocketBase's dashboard (/_/) on or off for an app; the returned job recreates the app. Rejects with a 422 for an app without the switch. */
export async function setSuiteDbAdmin(id: SuiteId, enabled: boolean): Promise<string> {
  return (await pb.send<{ job: { id: string } }>(`${BASE}/${id}/db-admin`, { method: 'POST', body: { enabled } })).job.id;
}

/** The database admin's sign-in, made on request and shown once; Yard keeps neither part. */
export interface DbAdminLogin {
  email: string;
  password: string;
}

/** Gives the app's database admin a new random password and returns it with the e-mail. Owner only; the switch must be on. */
export async function makeDbAdminLogin(id: SuiteId): Promise<DbAdminLogin> {
  return pb.send<DbAdminLogin>(`${BASE}/${id}/db-admin/login`, { method: 'POST' });
}

/** A Yard folder an app can see, as GET .../linked lists it. `link` is the name the app shows it under. */
export interface LinkedFolder {
  id: string;
  name: string;
  diskName: string;
  path: string;
  /** False while the folder's disk is not mounted. */
  available: boolean;
  link: string;
}

export interface LinkedFolders {
  folders: string[];
  linked: LinkedFolder[];
  /** The first release that reads linked folders; `outdated` is true when the installed one is older. */
  since: string;
  outdated: boolean;
}

export function getSuiteLinked(id: SuiteId): Promise<LinkedFolders> {
  return pb.send<LinkedFolders>(`${BASE}/${id}/linked`, { method: 'GET' });
}

/** Replaces the whole list of linked folders; the returned job rewrites the app's settings and recreates it. */
export async function setSuiteLinked(id: SuiteId, folders: string[]): Promise<string> {
  return (await pb.send<{ job: { id: string } }>(`${BASE}/${id}/linked`, { method: 'PUT', body: { folders } })).job.id;
}

/** The installed, running suite apps and their addresses for the rail's app switcher: Frameer's `useSuiteApps` parses the answer (`{"apps":[{id,name,url}]}`, the shape every suite app serves at /api/suite/apps). */
export function getSuiteSwitcher(): Promise<unknown> {
  return pb.send(`${BASE}/apps`, { method: 'GET' });
}
