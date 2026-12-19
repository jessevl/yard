/**
 * @file yearApi.ts
 * @description The box's year: days up, restarts, updates, backups and apps counted for a calendar year (contract: docs/api/year.md).
 * Used by: the year card on Overview, through `@/api`.
 */
import { pb } from './client';

export interface BoxYear {
  year: number;
  /** Distinct days with a host reading in the hourly history (kept for a year). */
  daysUp: number;
  /** Restarts Yard recorded (shut downs are not counted). */
  restarts: number;
  updates: { apps: number; host: number };
  backups: { ok: number; failed: number };
  apps: { total: number; added: number };
}

/** The year's counts; the current year when none is given. */
export function getYear(year?: number): Promise<BoxYear> {
  return pb.send<BoxYear>('/api/yard/year', { method: 'GET', query: year === undefined ? {} : { year } });
}
