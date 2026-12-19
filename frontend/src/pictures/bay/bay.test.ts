/**
 * @file bay.test.ts
 * @description An app's bay picture: the label's words, the page wash's hue, and the drawing (the crate and van only with an update, light and dark, 375 px, the crane's lift that ends and rests, reduced motion).
 * Used by: the test run.
 */
import { describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import * as containerModule from '@/pictures/kit/container';
import * as machines from '@/pictures/kit/machines';
import * as things from '@/pictures/kit/things';
import { LIFT_MAX_MS } from '@/pictures/kit/motion';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawAppBay } from './drawAppBay';
import { appBayModel, bayLabel, pageWash, washHue } from './model';

function app(patch: Partial<App> = {}): App {
  const c = { id: 'c', name: 'n', service: 's', image: 'i', condition: 'running', state: 'running', status: 'Up', health: 'healthy', exitCode: 0, oomKilled: false, restartCount: 0, created: '', ports: [], usage: null };
  return { slug: 'immich', name: 'Immich', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [c, c, c, c], healthy: 4, usage: null, version: '1', image: 'immich:1', hostNetwork: false, gpu: false, icon: { initials: 'IM', hue: 'blue' }, source: 'compose', ...patch } as App;
}

describe('bayLabel', () => {
  it('says all running, with and without an update', () => {
    expect(bayLabel(app())).toBe('Immich: 4 containers, all running.');
    expect(bayLabel(app({ updateAvailable: true }))).toBe('Immich: 4 containers, all running. An update is waiting at the gate.');
  });
  it('says what is wrong in words', () => {
    expect(bayLabel(app({ name: 'Paperless', state: 'restarting' }))).toBe('Paperless: 4 containers. It is restarting.');
    expect(bayLabel(app({ state: 'stopped', containers: [app().containers[0] as App['containers'][number]] }))).toBe('Immich: 1 container. It is stopped.');
  });
});

describe('page wash', () => {
  it('uses the icon hue and falls back to gray', () => {
    expect(washHue(app())).toBe('blue');
    expect(washHue(app({ icon: { initials: 'X', hue: 'chartreuse' } }))).toBe('gray');
    expect(pageWash(app())).toContain('var(--hue-blue-stroke) 10%');
    expect(pageWash(app())).not.toContain('coral');
  });
});

describe.each([false, true])('drawAppBay (dark: %s)', (dark) => {
  it('draws the bay alone without an update: no van, four containers', () => {
    const containers = vi.spyOn(containerModule, 'container');
    const van = vi.spyOn(machines, 'van');
    expect(drawAppBay(fakeContext(), testFrame({ dark }), appBayModel(app()))).toBe(false);
    expect(containers).toHaveBeenCalledTimes(4);
    expect(van).not.toHaveBeenCalled();
    vi.restoreAllMocks();
  });

  it('draws the van once and one more crate with an update, also at 375 px', () => {
    const containers = vi.spyOn(containerModule, 'container');
    const van = vi.spyOn(machines, 'van');
    drawAppBay(fakeContext(), testFrame({ dark, w: 375, h: 150 }), appBayModel(app({ updateAvailable: true })));
    expect(containers).toHaveBeenCalledTimes(5);
    expect(van).toHaveBeenCalledTimes(1);
    vi.restoreAllMocks();
  });
});

describe('the crane', () => {
  const restarting = appBayModel(app({ state: 'restarting' }));
  it('lifts while the restart is young, then holds still, and holds with reduced motion', () => {
    expect(drawAppBay(fakeContext(), testFrame({ now: 1000 }), restarting, 0)).toBe(true);
    expect(drawAppBay(fakeContext(), testFrame({ now: LIFT_MAX_MS + 1000 }), restarting, 0)).toBe(false);
    expect(drawAppBay(fakeContext(), testFrame({ now: 1000, reduced: true }), restarting, 0)).toBe(false);
  });
  it('does not move for an app that is not restarting', () => {
    expect(drawAppBay(fakeContext(), testFrame({ now: 1000 }), appBayModel(app({ state: 'unhealthy' })), 0)).toBe(false);
  });
});

describe('the kept version', () => {
  it('draws one more, faded, container at the bay side only when Yard keeps a version to roll back to', () => {
    const containers = vi.spyOn(containerModule, 'container');
    drawAppBay(fakeContext(), testFrame(), appBayModel(app(), false));
    const without = containers.mock.calls.length;
    drawAppBay(fakeContext(), testFrame(), appBayModel(app(), true));
    expect(containers.mock.calls.length - without).toBe(without + 1);
    vi.restoreAllMocks();
  });
  it('is still, also at 375 px and in the dark', () => {
    expect(drawAppBay(fakeContext(), testFrame({ dark: true, w: 375, h: 150 }), appBayModel(app(), true))).toBe(false);
  });
});

describe('weather over the bay', () => {
  it('hangs a cloud only when the app needs a look, with rain for a failure', () => {
    expect(appBayModel(app()).weather).toBeNull();
    expect(appBayModel(app({ state: 'unhealthy' })).weather).toBe('warn');
    expect(appBayModel(app({ state: 'restarting' })).weather).toBe('warn');
    expect(appBayModel(app({ state: 'failed' })).weather).toBe('bad');
  });

  it('draws one cloud for it, none for a calm app, in light, dark and at 375 px', () => {
    for (const dark of [false, true]) {
      const cloud = vi.spyOn(things, 'cloud');
      drawAppBay(fakeContext(), testFrame({ dark, w: 375, h: 150 }), appBayModel(app({ state: 'failed' })), null, 0);
      expect(cloud).toHaveBeenCalledTimes(1);
      cloud.mockClear();
      drawAppBay(fakeContext(), testFrame({ dark }), appBayModel(app()));
      expect(cloud).not.toHaveBeenCalled();
      cloud.mockRestore();
    }
  });

  it('lets the rain fall for 6 s then rests, and is still with reduced motion', () => {
    const failed = appBayModel(app({ state: 'failed' }));
    expect(drawAppBay(fakeContext(), testFrame({ now: 1000 }), failed, null, 0)).toBe(true);
    expect(drawAppBay(fakeContext(), testFrame({ now: 7000 }), failed, null, 0)).toBe(false);
    expect(drawAppBay(fakeContext(), testFrame({ now: 1000, reduced: true }), failed, null, 0)).toBe(false);
  });
});
