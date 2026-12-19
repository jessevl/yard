/**
 * @file prebuiltApi.ts
 * @description The pre-built apps catalogue: every entry with its state, version and placement (contract: docs/api/prebuilt.md). Installing a Yard app goes through suiteApi.
 * Used by: the prebuilt store, through `@/api`.
 */
import { pb } from './client';
import type { Placement } from './suiteApi';

export type PrebuiltState = 'not-installed' | 'installing' | 'running' | 'waiting' | 'attention' | 'stopped';

export interface PrebuiltEntry {
  id: string;
  name: string;
  summary: string;
  /** `yard` for Harbour, Drift, Lighthouse and Reel; `media` for the media stack. */
  section: 'yard' | 'media';
  image: string;
  webPort: number;
  files: string[];
  state: PrebuiltState;
  version: string;
  minimum: string;
  waitingFor?: string[];
  placement: Placement;
  installPath: string;
}

export async function listPrebuilt(): Promise<PrebuiltEntry[]> {
  return (await pb.send<{ entries: PrebuiltEntry[] }>('/api/yard/prebuilt', { method: 'GET' })).entries;
}
