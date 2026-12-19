/**
 * @file model.ts
 * @description The box's year as a picture model and as words: what each of the four plinths shows (month slabs, update containers, the jar of good backups, the bays) and the four lines that sit under them in the page. The words carry every number; the picture only rounds them to a few steps.
 * Used by: pictures/year/drawYear.ts, features/overview/YearCard.tsx.
 */
import type { BoxYear } from '@/api';
import { fillStep } from '../kit/steps';

export interface YearModel {
  /** A slab per month the box was up, at most 12. */
  slabs: number;
  /** A container per 50 updates, at most 4 (blue, teal, purple, orange). */
  containers: number;
  /** How full the jar is: good runs out of all runs in eighths, 0 with none. */
  jar: number;
  /** A bay per app, at most 4. */
  bays: number;
}

export function yearModel(y: BoxYear): YearModel {
  const updates = y.updates.apps + y.updates.host;
  const runs = y.backups.ok + y.backups.failed;
  return {
    slabs: Math.min(12, Math.ceil(y.daysUp / 30.4)),
    containers: Math.min(4, Math.ceil(updates / 50)),
    jar: runs > 0 ? fillStep(y.backups.ok / runs) : 0,
    bays: Math.min(4, Math.max(0, y.apps.total)),
  };
}

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** The four lines under the plinths, in order: days up, updates, backups, apps. */
export function yearLines(y: BoxYear): [string, string, string, string] {
  const updates = y.updates.apps + y.updates.host;
  const runs = y.backups.ok + y.backups.failed;
  const restarts = y.restarts === 0 ? 'no restarts' : `${y.restarts} planned ${y.restarts === 1 ? 'restart' : 'restarts'}`;
  return [
    `${count(y.daysUp, 'day')} up · ${restarts}`,
    updates === 0 ? 'No updates installed' : `${count(updates, 'update')} installed`,
    runs === 0 ? 'No backups yet' : `${count(runs, 'backup')}${y.backups.failed > 0 ? ` · ${y.backups.failed} failed` : ''}`,
    `${count(y.apps.total, 'app')}${y.apps.added > 0 ? ` · ${y.apps.added} added this year` : ''}`,
  ];
}

export const YEAR_KEY = 'yard-year-seen';

/**
 * Which year the card should show, or null. From 24 December to 1 January it shows the year that is ending (on 1 January, the one just ended) until that year has been closed; `?year=1` shows the current year at any time, so it can be checked outside December.
 */
export function yearToShow(now: Date, search: string, closed: string | null): number | null {
  if (new URLSearchParams(search).get('year') === '1') return now.getFullYear();
  const month = now.getMonth();
  const day = now.getDate();
  let year: number | null = null;
  if (month === 11 && day >= 24) year = now.getFullYear();
  else if (month === 0 && day === 1) year = now.getFullYear() - 1;
  if (year === null || closed === String(year)) return null;
  return year;
}
