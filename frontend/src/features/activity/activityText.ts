/**
 * @file activityText.ts
 * @description Words and filters for the activity feed: who an actor string means, which group it belongs to, and the level and actor filters the page applies to the entries it has loaded. The server pages by time only, so filtering is on the loaded pages and the page says so.
 * Used by: the Activity page and its side panel.
 */
import type { ActivityEntry, ActivityLevel } from '@/api';

/** "system", "schedule:nightly" or "user:<id>" as a person reads it. */
export function actorLabel(actor: string): string {
  if (actor === 'system' || !actor) return 'Yard';
  if (actor.startsWith('schedule:')) return `Schedule ${actor.slice('schedule:'.length)}`;
  if (actor.startsWith('user:')) return 'An admin';
  return actor;
}

export type ActorGroup = 'system' | 'schedule' | 'user';

export function actorGroup(actor: string): ActorGroup {
  if (actor.startsWith('schedule:')) return 'schedule';
  if (actor.startsWith('user:')) return 'user';
  return 'system';
}

export const ACTOR_GROUPS: readonly { value: ActorGroup; label: string }[] = [
  { value: 'system', label: 'Yard itself' },
  { value: 'schedule', label: 'Schedules' },
  { value: 'user', label: 'People' },
];

export const LEVELS: readonly { value: ActivityLevel; label: string }[] = [
  { value: 'failed', label: 'Failed' },
  { value: 'watch', label: 'Watch' },
  { value: 'info', label: 'Routine' },
];

export interface ActivityFilter {
  level?: ActivityLevel;
  actor?: ActorGroup;
}

export function filterActivity(items: readonly ActivityEntry[], filter: ActivityFilter): ActivityEntry[] {
  return items.filter((entry) => (!filter.level || entry.level === filter.level) && (!filter.actor || actorGroup(entry.actor) === filter.actor));
}
