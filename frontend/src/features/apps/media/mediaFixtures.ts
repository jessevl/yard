/**
 * @file mediaFixtures.ts
 * @description Catalogue entries and jobs for the media tests.
 */
import type { Job, PrebuiltEntry } from '@/api';
import { MEDIA_IDS } from '@/icons/mediaMarks';
import { mediaName } from '@/lib/mediaText';

export const system = { serial: 'S1', name: 'system' };
export const data1 = { serial: 'S2', name: 'data1' };

export function media(id: string, extra: Partial<PrebuiltEntry> = {}): PrebuiltEntry {
  return {
    id,
    name: mediaName(id),
    summary: `${mediaName(id)} does things.`,
    section: 'media',
    image: `lscr.io/linuxserver/${id}`,
    webPort: 1,
    files: [],
    state: 'not-installed',
    version: '1.0',
    minimum: '1.0',
    placement: { state: system, files: data1 },
    installPath: '',
    ...extra,
  };
}

/** The media app, not installed, with the entries in `installed` running. */
export function mediaList(installed: readonly string[] = [], extra: Record<string, Partial<PrebuiltEntry>> = {}): PrebuiltEntry[] {
  return MEDIA_IDS.map((id) => media(id, { state: installed.includes(id) ? 'running' : 'not-installed', ...extra[id] }));
}

export const job = (id: string, status: Job['status'], extra: Partial<Job> = {}): Job => ({ id, kind: 'media', resource: '', status, progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '', ...extra });
