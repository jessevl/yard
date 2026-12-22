/**
 * @file compassApi.ts
 * @description Compass, the local AI companion for the apps, as Yard runs it (contract: docs/api/compass.md): its state, what it runs on, the models still on their way, the suite apps it serves with their switches, the disk it takes, and switching it on or off, an app's switch, Check now, Update and Remove. No token ever comes back.
 * Used by: the Compass settings page, through `@/api`.
 */
import { pb } from './client';

type CompassState = 'off' | 'starting' | 'loading' | 'ready' | 'stopped';

/** One model still downloading, being checked or loading. `name` is the capability (text, vision, embed_text, embed_image, voice, faces). */
export interface CompassLoading {
  name: string;
  model: string;
  stage: 'download' | 'verify' | 'load' | string;
  /** 0 to 1; meaningful for download and verify. */
  progress: number;
}

export interface CompassApp {
  id: string;
  name: string;
  /** The app's own switch. */
  on: boolean;
  /** The app holds Compass's address and its token. */
  connected: boolean;
  /** When the app last asked Compass something (Yard's own checks do not count). */
  lastUsed?: string;
  /** Why the app's compose file could not be connected, in plain words. */
  problem?: string;
}

interface CompassGpu {
  present: boolean;
  name?: string;
  /** The card is set up, so Compass is started on it. */
  usable: boolean;
}

/** Compass's image on its way: download bytes, then the layers being unpacked. */
export interface CompassDownload {
  stage: 'download' | 'unpack';
  done: number;
  /** 0 while the size is not known yet. */
  total: number;
  /** Bytes per second, and the seconds left at that speed; absent while unknown. */
  speed?: number;
  left?: number;
}

export interface CompassStatus {
  on: boolean;
  installed: boolean;
  state: CompassState;
  version: string;
  device?: string;
  gpu: CompassGpu;
  models: Record<string, string>;
  tasks: number;
  loading: CompassLoading[];
  /** Only while Compass's image is downloaded. */
  download?: CompassDownload;
  apps: CompassApp[];
  disk: { models: number; cache: number };
  update?: string;
  /** Why the last start failed, in plain words; Yard waits for Start again. */
  error?: string;
  job?: { id: string; kind: string };
}

interface CompassJob {
  job: { id: string };
}

export async function getCompass(): Promise<CompassStatus> {
  return pb.send<CompassStatus>('/api/yard/compass', { method: 'GET' });
}

export async function setCompassOn(on: boolean): Promise<CompassJob> {
  return pb.send<CompassJob>('/api/yard/compass', { method: 'PUT', body: { on } });
}

export async function setCompassApp(id: string, on: boolean): Promise<CompassStatus> {
  return pb.send<CompassStatus>(`/api/yard/compass/apps/${encodeURIComponent(id)}`, { method: 'PUT', body: { on } });
}

/** Looks for a newer release now; a registry that does not answer is said in the insight's `update.problem`. */
export async function checkCompass(): Promise<void> {
  await pb.send('/api/yard/compass/check', { method: 'POST' });
}

export async function updateCompass(): Promise<CompassJob> {
  return pb.send<CompassJob>('/api/yard/compass/update', { method: 'POST' });
}

/** `models` also deletes the downloaded models and the cache. */
export async function removeCompass(models: boolean): Promise<CompassJob> {
  return pb.send<CompassJob>('/api/yard/compass/remove', { method: 'POST', body: { models } });
}
