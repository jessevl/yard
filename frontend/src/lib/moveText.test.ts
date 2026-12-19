/**
 * @file moveText.test.ts
 * @description The words of a move: what it moves, its status as an icon and a word, the step list for each kind with where it is, time left, the pane's count and which moves a disk is in.
 */
import { describe, expect, it } from 'vitest';
import { move, plan } from './moveFixtures';
import { aboutDuration, canRemoveSource, movesOnDisk, moveStatus, moveTitle, moveWhat, planBlocked, planProblems, progressText, runningCount, stepsOf, timeLeft } from './moveText';

describe('what a move says', () => {
  it('names an app’s files, a folder and copied-in folders', () => {
    expect(moveWhat(move())).toBe('Lighthouse files');
    expect(moveWhat(move({ kind: 'app-state' }))).toBe('Lighthouse’s app data');
    expect(stepsOf(move({ kind: 'app-state', phase: 'copy', state: 'running' })).map((s) => s.step.id)).toEqual(stepsOf(move()).map((s) => s.step.id));
    expect(moveWhat(move({ kind: 'folder', sources: ['/mnt/data1/Photos'] }))).toBe('Photos');
    expect(moveWhat(move({ kind: 'copy-in', sources: ['/mnt/usb/Photos', '/mnt/usb/Drive', '/mnt/usb/video'] }))).toBe('Photos and 2 more');
    expect(moveTitle(move())).toBe('Lighthouse files from system to data1');
  });

  it('gives every state an icon and a word', () => {
    for (const state of ['planned', 'queued', 'running', 'paused', 'verifying', 'switching', 'done', 'failed', 'cancelled'] as const) {
      const s = moveStatus(move({ state, phase: 'copy' }));
      expect(s.label).not.toBe('');
      expect(s.icon).toBeTruthy();
    }
    expect(moveStatus(move({ state: 'running', phase: 'copy-again' })).label).toBe('Copying again');
    expect(moveStatus(move({ state: 'failed', report: { differenceCount: 2 } as never })).label).toBe('Check found differences');
  });

  it('says how long and how far', () => {
    expect(aboutDuration(30)).toBe('under a minute');
    expect(aboutDuration(120)).toBe('about 2 minutes');
    expect(aboutDuration(5 * 3600)).toBe('about 5 hours');
    expect(timeLeft(4 * 3600 + 20 * 60)).toBe('4 h 20 min left');
    expect(progressText(move({ state: 'running', progress: { bytes: 0, rate: 0, percent: 29, files: 0, etaSeconds: 600, updatedAt: '' } }))).toBe('29% · 10 min left');
    expect(progressText(move({ state: 'queued' }))).toBe('');
  });
});

describe('steps', () => {
  const labels = (m: Parameters<typeof stepsOf>[0]) => stepsOf(m).map((s) => `${s.step.label}:${s.state}`);
  it('lists an app’s files', () => {
    expect(labels(move({ phase: 'last-pass', state: 'running' }))).toEqual([
      'Copy:done', 'Copy again:done', 'Stop the app:done', 'Last pass:now', 'Check:later', 'Switch:later', 'Start the app:later', 'Done:later',
    ]);
  });
  it('has fewer steps for a copy in and marks all done at the end', () => {
    expect(labels(move({ kind: 'copy-in', phase: 'verify', state: 'verifying' }))).toEqual(['Copy:done', 'Check:now', 'Done:later']);
    expect(labels(move({ kind: 'folder', phase: 'done', state: 'done' })).every((l) => l.endsWith(':done'))).toBe(true);
  });
});

describe('counts and plans', () => {
  it('counts running and queued moves for the pane, and finds a disk’s open moves', () => {
    const list = [move({ id: 'a', state: 'running' }), move({ id: 'b', state: 'queued' }), move({ id: 'c', state: 'done' }), move({ id: 'd', state: 'paused' })];
    expect(runningCount(list)).toBe(2);
    expect(movesOnDisk(list, 'D1').map((m) => m.id)).toEqual(['a', 'b', 'd']);
    expect(movesOnDisk(list, 'OTHER')).toEqual([]);
  });

  it('blocks a plan with problems or a disk that does not fit, naming the disk', () => {
    expect(planBlocked(move())).toBe(false);
    expect(planBlocked(null)).toBe(true);
    const base = plan();
    const tight = move({ plan: { ...base, ok: false, disks: base.disks.map((d) => (d.role === 'destination' ? { ...d, fits: false } : d)) } });
    expect(planBlocked(tight)).toBe(true);
    expect(planProblems(tight)).toEqual(['data1 does not have the room.']);
  });

  it('offers removing only for a finished, checked folder or app move', () => {
    const done = move({ state: 'done', report: { verified: true, sourceRemoved: false } as never });
    expect(canRemoveSource(done)).toBe(true);
    expect(canRemoveSource({ ...done, kind: 'copy-in' })).toBe(false);
    expect(canRemoveSource({ ...done, state: 'failed' })).toBe(false);
    expect(canRemoveSource({ ...done, report: { verified: true, sourceRemoved: true } as never })).toBe(false);
  });
});
