/**
 * @file model.ts
 * @description The rules behind "the morning after" card as pure functions: which activity entries belong to the night (created from 22:00 the evening before to 07:00 of today, local time), the lines the card shows (at most five, oldest first so the newest is last, with a count of the rest), and when the card is due (05:00 to 14:00, once a day, only when something happened).
 * Used by: features/overview/MorningCard.tsx.
 */
import type { ActivityEntry } from '@/api';

export const MORNING_KEY = 'yard-morning-seen';
export const MORNING_LINES = 5;
/** The card shows from 05:00 up to, not including, 14:00. */
const SHOW_FROM = 5;
const SHOW_UNTIL = 14;

export interface MorningLines {
  lines: ActivityEntry[];
  /** Entries of the night beyond the lines shown. */
  more: number;
}

/** The local date as `YYYY-MM-DD`, what `yard-morning-seen` holds. */
export function localDate(now: Date): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`;
}

/** Entries created in the night before `now`: from 22:00 the day before (included) to 07:00 of `now`'s date (not included). Oldest first; the five newest are shown. */
export function morningLines(items: readonly ActivityEntry[], now: Date): MorningLines {
  const from = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1, 22, 0, 0, 0).getTime();
  const to = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 7, 0, 0, 0).getTime();
  const night = items
    .map((entry) => ({ entry, at: Date.parse(entry.created) }))
    .filter(({ at }) => at >= from && at < to)
    .sort((a, b) => a.at - b.at)
    .map(({ entry }) => entry);
  return { lines: night.slice(-MORNING_LINES), more: Math.max(0, night.length - MORNING_LINES) };
}

/** True from 05:00 to 14:00 when the night has at least one line and the card was not already shown today. */
export function morningDue(now: Date, night: MorningLines, seen: string | null): boolean {
  const hour = now.getHours();
  return hour >= SHOW_FROM && hour < SHOW_UNTIL && night.lines.length > 0 && seen !== localDate(now);
}

/** `HH:MM` in local time. */
export function clockOf(entry: Pick<ActivityEntry, 'created'>): string {
  const at = new Date(entry.created);
  return `${String(at.getHours()).padStart(2, '0')}:${String(at.getMinutes()).padStart(2, '0')}`;
}
