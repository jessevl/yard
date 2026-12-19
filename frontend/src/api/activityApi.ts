/**
 * @file activityApi.ts
 * @description The activity feed, newest first and paged by `created` (contract: docs/api/activity.md).
 * Used by: the activity store, through `@/api`.
 */
import { pb } from './client';

export type ActivityLevel = 'info' | 'watch' | 'failed';

export interface ActivityEntry {
  id: string;
  created: string;
  updated: string;
  kind: string;
  level: ActivityLevel;
  title: string;
  detail: string;
  link: string;
  actor: string;
  count: number;
}

interface ActivityPage {
  items: ActivityEntry[];
  /** The `before` of the next page; empty on the last one. */
  next: string;
}

export async function listActivity(limit: number, before?: string): Promise<ActivityPage> {
  return pb.send<ActivityPage>('/api/yard/activity', { method: 'GET', query: before ? { limit, before } : { limit } });
}
