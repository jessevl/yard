/**
 * @file morning.test.ts
 * @description The night's window and the card's show rules: 21:59 is out, 22:00 is in, 07:00 is out; at most five lines, newest last, with the count of the rest; shown from 05:00 to 14:00, once a day, only with at least one line.
 * Used by: the test run.
 */
import { describe, expect, it } from 'vitest';
import type { ActivityEntry } from '@/api';
import { localDate, morningDue, morningLines } from './model';

const entry = (id: string, created: Date): ActivityEntry => ({ id, created: created.toISOString(), updated: '', kind: 'k', level: 'info', title: id, detail: '', link: '', actor: '', count: 1 }) as ActivityEntry;
const now = new Date(2026, 10, 2, 8, 30);
const at = (day: number, h: number, m = 0) => new Date(2026, 10, day, h, m);

describe('morningLines', () => {
  it('starts at 22:00 the evening before and ends before 07:00', () => {
    const items = [entry('before', at(1, 21, 59)), entry('start', at(1, 22, 0)), entry('end', at(2, 6, 59)), entry('after', at(2, 7, 0))];
    expect(morningLines(items, now).lines.map((e) => e.id)).toEqual(['start', 'end']);
  });

  it('shows the five newest, oldest first, and counts the rest', () => {
    const items = Array.from({ length: 7 }, (_, i) => entry(`e${i}`, at(2, 1, i * 10)));
    const { lines, more } = morningLines([...items].reverse(), now);
    expect(lines.map((e) => e.id)).toEqual(['e2', 'e3', 'e4', 'e5', 'e6']);
    expect(more).toBe(2);
  });
});

describe('morningDue', () => {
  const night = morningLines([entry('x', at(2, 3))], now);
  it('shows between 05:00 and 14:00 only', () => {
    expect(morningDue(at(2, 4, 59), night, null)).toBe(false);
    expect(morningDue(at(2, 5, 0), night, null)).toBe(true);
    expect(morningDue(at(2, 13, 59), night, null)).toBe(true);
    expect(morningDue(at(2, 14, 0), night, null)).toBe(false);
  });
  it('needs a line and a day not yet seen', () => {
    expect(morningDue(now, { lines: [], more: 0 }, null)).toBe(false);
    expect(morningDue(now, night, localDate(now))).toBe(false);
    expect(morningDue(now, night, '2026-11-01')).toBe(true);
  });
});
