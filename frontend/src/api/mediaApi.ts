/**
 * @file mediaApi.ts
 * @description The media stack (contract: docs/api/media.md): setting up a set of apps, one app's sign-in and API key. Everything long returns a job; its progress arrives on `jobs/<id>` (see jobsApi). The password and the API key are sent or read once and never kept by the screen.
 * Used by: the media store and the media screens, through `@/api`.
 */
import { pb } from './client';

export interface MediaSetupRequest {
  apps: string[];
  user: string;
  password: string;
  filesDisk?: string;
}

export interface MediaSetupStarted {
  jobs: { app: string; jobId: string }[];
}

/** One app's media folder (its /data), and the disk it is on. */
interface MediaFolderUse {
  app: string;
  name: string;
  path: string;
  disk: string;
}

/** Where each installed app keeps the media folder; `problem` is a sentence when they are not all the same folder. */
export interface MediaFolders {
  uses: MediaFolderUse[];
  problem: string;
}

export interface MediaApp {
  user: string;
  /** Masked: only the last four characters show. */
  apiKey: string;
  folders: MediaFolders;
}

const BASE = '/api/yard/media';
const one = (id: string) => `${BASE}/${encodeURIComponent(id)}`;
const jobOf = async (promise: Promise<{ job: { id: string } } | { jobId: string }>): Promise<string> => {
  const answer = await promise;
  return 'job' in answer ? answer.job.id : answer.jobId;
};

export async function setupMedia(request: MediaSetupRequest): Promise<MediaSetupStarted> {
  return pb.send<MediaSetupStarted>(`${BASE}/setup`, { method: 'POST', body: request });
}

export async function getMediaApp(id: string): Promise<MediaApp> {
  return pb.send<MediaApp>(one(id), { method: 'GET' });
}

/** Sets a new password in the app; the value is sent once. Returns the job's id. */
export async function resetMediaPassword(id: string, password: string): Promise<string> {
  return jobOf(pb.send(`${one(id)}/password`, { method: 'POST', body: { password } }));
}

/** The real key, once; audited as `media.key.reveal`. */
export async function revealMediaKey(id: string): Promise<string> {
  return (await pb.send<{ apiKey: string }>(`${one(id)}/key/reveal`, { method: 'POST' })).apiKey;
}

/** A new key, . Returns the job's id. */
export async function rotateMediaKey(id: string): Promise<string> {
  return jobOf(pb.send(`${one(id)}/key/rotate`, { method: 'POST' }));
}

/** Points every app that uses another media folder at the one Reel uses. Returns the job's id. */
export async function matchMediaFolders(): Promise<string> {
  return jobOf(pb.send(`${BASE}/folders/match`, { method: 'POST' }));
}
