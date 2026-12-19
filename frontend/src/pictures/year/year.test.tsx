/**
 * @file year.test.tsx
 * @description The box's year: the model's steps, the four lines of words, the date window of the card (23 Dec no, 24 Dec yes, 1 Jan yes of the year just ended, 2 Jan no, `?year=1` always, closed no), and what the drawing puts on each plinth.
 * Used by: the test run.
 */
import { render } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { BoxYear } from '@/api';
import * as containerModule from '../kit/container';
import { fakeContext, testFrame } from '../kit/test/fakeContext';
import * as things from '../kit/things';
import { drawYear } from './drawYear';
import { YearPicture } from './index';
import { yearLines, yearModel, yearToShow } from './model';

const year = (o: Partial<BoxYear> = {}): BoxYear => ({
  year: 2026,
  daysUp: 361,
  restarts: 2,
  updates: { apps: 200, host: 14 },
  backups: { ok: 363, failed: 2 },
  apps: { total: 9, added: 3 },
  ...o,
});

describe('yearModel', () => {
  it('rounds the counts to the plinths', () => {
    expect(yearModel(year())).toEqual({ slabs: 12, containers: 4, jar: 1, bays: 4 });
    expect(yearModel(year({ daysUp: 31, updates: { apps: 1, host: 0 }, apps: { total: 2, added: 0 }, backups: { ok: 1, failed: 1 } }))).toEqual({ slabs: 2, containers: 1, jar: 0.5, bays: 2 });
    expect(yearModel(year({ daysUp: 0, updates: { apps: 0, host: 0 }, backups: { ok: 0, failed: 0 }, apps: { total: 0, added: 0 } }))).toEqual({ slabs: 0, containers: 0, jar: 0, bays: 0 });
  });
});

describe('yearLines', () => {
  it('says the numbers in words', () => {
    expect(yearLines(year())).toEqual(['361 days up · 2 planned restarts', '214 updates installed', '365 backups · 2 failed', '9 apps · 3 added this year']);
  });
  it('says no restarts, one of a thing, and nothing yet', () => {
    expect(yearLines(year({ restarts: 0, daysUp: 1, backups: { ok: 1, failed: 0 }, apps: { total: 1, added: 0 }, updates: { apps: 0, host: 0 } }))).toEqual(['1 day up · no restarts', 'No updates installed', '1 backup', '1 app']);
    expect(yearLines(year({ restarts: 1, backups: { ok: 0, failed: 0 } }))[0]).toBe('361 days up · 1 planned restart');
    expect(yearLines(year({ backups: { ok: 0, failed: 0 } }))[2]).toBe('No backups yet');
  });
});

describe('yearToShow', () => {
  const at = (iso: string, search = '', closed: string | null = null) => yearToShow(new Date(iso), search, closed);
  it('opens on 24 December and shows the ending year', () => {
    expect(at('2026-12-23T12:00:00')).toBeNull();
    expect(at('2026-12-24T00:00:00')).toBe(2026);
    expect(at('2026-12-31T23:00:00')).toBe(2026);
  });
  it('still shows the year just ended on 1 January and not on 2 January', () => {
    expect(at('2027-01-01T12:00:00')).toBe(2026);
    expect(at('2027-01-02T00:00:00')).toBeNull();
  });
  it('stays away once closed, for that year only', () => {
    expect(at('2026-12-28T12:00:00', '', '2026')).toBeNull();
    expect(at('2026-12-28T12:00:00', '', '2025')).toBe(2026);
  });
  it('shows the current year at any time with ?year=1, even when closed', () => {
    expect(at('2026-07-04T12:00:00', '?year=1')).toBe(2026);
    expect(at('2026-12-28T12:00:00', '?year=1', '2026')).toBe(2026);
    expect(at('2026-07-04T12:00:00', '?year=2')).toBeNull();
  });
});

describe('drawYear', () => {
  it('puts a container per step, one jar and a bay per app', () => {
    const containers = vi.spyOn(containerModule, 'container');
    const jars = vi.spyOn(things, 'jar');
    for (const dark of [false, true]) {
      expect(drawYear(fakeContext(), testFrame({ dark, w: 800, h: 220 }), yearModel(year()))).toBe(false);
    }
    expect(containers).toHaveBeenCalledTimes(16);
    expect(jars).toHaveBeenCalledTimes(2);
    containers.mockClear();
    drawYear(fakeContext(), testFrame({ w: 375, h: 180 }), { slabs: 3, containers: 2, jar: 0.5, bays: 1 });
    expect(containers).toHaveBeenCalledTimes(3);
    containers.mockRestore();
    jars.mockRestore();
  });

  it('draws more with more months up', () => {
    const none = fakeContext();
    drawYear(none, testFrame({ w: 800, h: 220 }), { slabs: 0, containers: 0, jar: 0, bays: 0 });
    const full = fakeContext();
    drawYear(full, testFrame({ w: 800, h: 220 }), { slabs: 12, containers: 0, jar: 0, bays: 0 });
    expect(full.calls.fill ?? 0).toBeGreaterThan(none.calls.fill ?? 0);
  });
});

describe('YearPicture', () => {
  it('is a sized decoration', () => {
    const { container } = render(<YearPicture model={yearModel(year())} className="h-[220px] w-full" />);
    expect(container.firstElementChild).toHaveAttribute('aria-hidden', 'true');
    expect(container.firstElementChild).toHaveClass('h-[220px]');
  });
});
