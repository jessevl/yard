/**
 * @file model.test.ts
 * @description Tests of the yard's model: slot order, the crane's slot, the six-bay cap, ignored apps, alert links, problems, crates, backups, trees, power and the words of the label.
 * Used by: the test run.
 */
import { describe, expect, it } from 'vitest';
import { alert, app, backups, summary } from './fixtures';
import { yardLabel, yardModel, type YardInput } from './model';

const input = (o: Partial<YardInput> = {}): YardInput => ({ apps: [], alerts: [], summary: summary(), backups: null, offline: false, hovered: null, ...o });
const slugs = (m: ReturnType<typeof yardModel>) => m.bays.map((b) => b?.slug ?? null);

describe('yardModel slots', () => {
  it('puts failed before warn before pinned before name', () => {
    const m = yardModel(
      input({
        apps: [app('delta'), app('charlie', { pinned: true }), app('bravo', { state: 'unhealthy' }), app('alpha'), app('echo', { state: 'failed' })],
      }),
    );
    expect(slugs(m)).toEqual(['echo', 'bravo', 'charlie', 'alpha', 'delta']);
    expect(m.crane).toBeNull();
  });

  it('gives the crane app slot 5 and fills 0..4 with the rest', () => {
    const apps = ['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((s) => app(s));
    apps[2] = app('c', { state: 'restarting' });
    const m = yardModel(input({ apps }));
    expect(m.crane).toBe('c');
    expect(m.bays).toHaveLength(6);
    expect(m.bays[5]?.slug).toBe('c');
    expect(slugs(m).slice(0, 5)).toEqual(['a', 'b', 'd', 'e', 'f']);
    expect(m.more).toBe(1);
  });

  it('leaves holes in front of the crane when few apps are there', () => {
    const m = yardModel(input({ apps: [app('a'), app('p', { state: 'updating' })] }));
    expect(m.crane).toBe('p');
    expect(slugs(m)).toEqual(['a', null, null, null, null, 'p']);
    expect(m.more).toBe(0);
  });

  it('shows 6 bays and counts the rest for 9 apps, and leaves ignored apps out', () => {
    const apps = Array.from({ length: 9 }, (_, i) => app(`app${i}`));
    expect(yardModel(input({ apps })).more).toBe(3);
    expect(yardModel(input({ apps })).bays).toHaveLength(6);
    const m = yardModel(input({ apps: [app('a'), app('b', { ignored: true })] }));
    expect(slugs(m)).toEqual(['a']);
  });

  it('the crane works on the first restarting or busy app by name', () => {
    const m = yardModel(input({ apps: [app('zed', { state: 'restarting' }), app('abe', { state: 'deploying' }), app('mid', { state: 'unhealthy' })] }));
    expect(m.crane).toBe('abe');
  });

  it('is loading while the list has not arrived', () => {
    expect(yardModel(input({ apps: null })).loading).toBe(true);
    expect(yardModel(input()).loading).toBe(false);
  });
});

describe('yardModel problems', () => {
  it('maps an alert to its bay, or to the office', () => {
    const m = yardModel(
      input({
        apps: [app('immich'), app('paperless')],
        alerts: [
          alert({ link: '/apps/immich/logs', level: 'failed', title: 'Immich is down' }),
          alert({ link: '/storage', level: 'watch', title: 'A disk is hot' }),
          alert({ link: '/apps/gone', level: 'watch', title: 'Gone app' }),
        ],
      }),
    );
    expect(m.problems.map((p) => [p.target, p.level])).toEqual([
      ['immich', 'bad'],
      ['office', 'warn'],
    ]);
    expect(m.office).toBe('warn');
  });

  it('adds bays that are failed or warn without an alert, worst first, at most 3', () => {
    const m = yardModel(input({ apps: [app('a', { state: 'unhealthy' }), app('b', { state: 'failed' }), app('c', { state: 'restarting' }), app('d', { state: 'unhealthy' })] }));
    expect(m.problems).toHaveLength(3);
    expect(m.problems[0]).toMatchObject({ target: 'b', level: 'bad' });
  });

  it('keeps the worse level when a bay has two problems', () => {
    const m = yardModel(input({ apps: [app('a', { state: 'unhealthy' })], alerts: [alert({ link: '/apps/a', level: 'failed', title: 'A failed' })] }));
    expect(m.problems).toEqual([{ target: 'a', level: 'bad', text: 'A failed' }]);
  });
});

describe('yardModel the rest', () => {
  it('collects crates in app colours, Drift in its own key, at most 5', () => {
    const apps = [app('drift', { updateAvailable: true, image: 'ghcr.io/jessevl/drift:1' }), ...['a', 'b', 'c', 'd', 'e', 'f'].map((s) => app(s, { updateAvailable: true }))];
    const m = yardModel(input({ apps }));
    expect(m.crates).toHaveLength(5);
    expect(m.crates[0]).toBe('drift');
  });

  it('reads the backup state', () => {
    expect(yardModel(input({ backups: backups('succeeded', 'failed') })).backup).toBe('failed');
    expect(yardModel(input({ backups: backups('failed', 'running') })).backup).toBe('running');
    expect(yardModel(input({ backups: backups('waiting', 'running-flag') })).backup).toBe('running');
    expect(yardModel(input({ backups: backups('succeeded', 'never') })).backup).toBe('idle');
    expect(yardModel(input()).backup).toBe('idle');
  });

  it('grows a tree per 30 days of uptime', () => {
    expect(yardModel(input({ summary: summary(86400 * 29) })).trees).toBe(0);
    expect(yardModel(input({ summary: summary(86400 * 65) })).trees).toBe(2);
    expect(yardModel(input({ summary: null })).trees).toBe(0);
  });

  it('is dark when offline, waking soon after boot while an app is not settled, else on', () => {
    expect(yardModel(input({ offline: true })).power).toBe('dark');
    expect(yardModel(input({ summary: summary(300), apps: [app('a', { state: 'restarting' })] })).power).toBe('waking');
    expect(yardModel(input({ summary: summary(300), apps: [app('a')] })).power).toBe('on');
    expect(yardModel(input({ summary: summary(86400), apps: [app('a', { state: 'restarting' })] })).power).toBe('on');
  });

  it('is working while an app is busy or a backup runs', () => {
    expect(yardModel(input({ apps: [app('a', { state: 'updating' })] })).working).toBe(true);
    expect(yardModel(input({ backups: backups('running') })).working).toBe(true);
    expect(yardModel(input({ apps: [app('a')] })).working).toBe(false);
  });
});

describe('yardLabel', () => {
  it('says the yard is being read while loading', () => {
    expect(yardLabel(yardModel(input({ apps: null })))).toBe('The yard is being read.');
  });

  it('is short when all is calm', () => {
    expect(yardLabel(yardModel(input({ apps: ['a', 'b', 'c', 'd'].map((s) => app(s)) })))).toBe('The yard: 4 apps, all running.');
  });

  it('names problems first, then the gate and the backup', () => {
    const apps = [...Array.from({ length: 8 }, (_, i) => app(`app${i}`, { updateAvailable: i < 2 })), app('paperless', { state: 'restarting' })];
    const label = yardLabel(yardModel(input({ apps, backups: backups('failed') })));
    expect(label).toBe('The yard: 6 of 9 apps. Paperless is restarting. 2 updates are waiting at the gate. A backup failed.');
  });

  it('handles one update and no apps', () => {
    expect(yardLabel(yardModel(input({ apps: [app('a', { updateAvailable: true })] })))).toBe('The yard: 1 app. 1 update is waiting at the gate.');
    expect(yardLabel(yardModel(input()))).toBe('The yard: no apps yet.');
  });
});
