/**
 * @file bulkTargets.test.ts
 * @description The bulk bar acts only on the ticked apps an action makes sense for.
 */
import { describe, expect, it } from 'vitest';
import type { App } from '@/api';
import { bulkTargets } from './bulkTargets';
import { headerMenuItems } from './headerMenuItems';

const app = (slug: string, patch: Partial<App> = {}) => ({ slug, name: slug, state: 'running', managed: true, adoptable: false, updateAvailable: false, containers: [{ state: 'running', condition: 'running' }], ...patch }) as unknown as App;
const stopped = app('b', { state: 'stopped', containers: [{ state: 'exited', condition: 'stopped' } as never] });
const APPS = [app('a', { updateAvailable: true }), stopped, app('c', { managed: false, updateAvailable: true })];
const slugs = (list: App[]) => list.map((a) => a.slug);

describe('bulkTargets', () => {
  it('starts the stopped, stops and restarts the running', () => {
    expect(slugs(bulkTargets(APPS, 'start'))).toEqual(['b']);
    expect(slugs(bulkTargets(APPS, 'stop'))).toEqual(['a', 'c']);
    expect(slugs(bulkTargets(APPS, 'restart'))).toEqual(['a', 'c']);
  });
  it('updates only managed apps with a newer image', () => {
    expect(slugs(bulkTargets(APPS, 'update'))).toEqual(['a']);
  });
});

describe('headerMenuItems', () => {
  const on = { onShell: () => undefined, onRemove: () => undefined, onAdopt: () => undefined, onReview: () => undefined, onRollback: () => undefined, onLogs: () => undefined };
  const labels = (a: App, can: { rollback: boolean; review: boolean; busy: boolean }) => headerMenuItems(a, can, () => undefined, on).map((i) => i.label);
  it('offers Roll back only when History has a version to go back to', () => {
    expect(labels(APPS[0] as App, { rollback: true, review: true, busy: false })).toEqual(['Review update', 'Roll back…', 'Recreate', 'Shell', 'Logs', 'Remove…']);
    expect(labels(APPS[0] as App, { rollback: false, review: false, busy: false })).not.toContain('Roll back…');
  });
  it('offers Adopt, not Remove, for an app Yard did not start', () => {
    expect(labels(app('x', { managed: false, adoptable: true }), { rollback: false, review: false, busy: false })).toEqual(['Shell', 'Logs', 'Adopt…']);
  });
});
