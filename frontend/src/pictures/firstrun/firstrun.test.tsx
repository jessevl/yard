/**
 * @file firstrun.test.tsx
 * @description The first-run picture: the stage for every wizard step; each stage draws in light and dark at the band's desktop and phone sizes; the newest part grows over 900 ms and then the picture rests; reduced motion draws every stage complete; the jars follow the chosen disks (one to four); the real yard draws at the end.
 */
import { render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as containerModule from '../kit/container';
import { fakeContext, testFrame, testPalette } from '../kit/test/fakeContext';
import * as thingsModule from '../kit/things';
import { app as appFixture, summary } from '../yard/fixtures';
import { yardModel } from '../yard/model';
import { GROW_MS, drawFirstRun, jarCount, type FirstRunModel } from './drawFirstRun';
import { FirstRunPicture } from './index';
import { STAGES, stageOf, type FirstRunStage } from './stage';

afterEach(() => {
  globalThis.__media = () => false;
  vi.restoreAllMocks();
});

const model = (stage: FirstRunStage, o: Partial<FirstRunModel> = {}): FirstRunModel => ({ stage, disks: 2, app: 'drift', changedAt: null, ...o });
const draw = (m: FirstRunModel, o: Parameters<typeof testFrame>[0] = {}) => {
  const c = fakeContext();
  const dark = o.dark ?? false;
  const result = drawFirstRun(c, testFrame({ w: 520, h: 180, ...o }), m, { yp: testPalette(dark), hour: 12 });
  return { c, result };
};

describe('stageOf', () => {
  it('maps every wizard step', () => {
    expect(stageOf({ step: 'name', accountForm: false })).toBe('plot');
    expect(stageOf({ step: 'account', accountForm: false })).toBe('plot');
    expect(stageOf({ step: 'account', accountForm: true })).toBe('fence');
    expect(stageOf({ step: null, accountForm: false })).toBe('fence');
    expect(stageOf({ step: 'disks', accountForm: false })).toBe('disks');
    expect(stageOf({ step: 'reach', accountForm: false })).toBe('reach');
    expect(stageOf({ step: 'backups', accountForm: false })).toBe('backups');
    expect(stageOf({ step: 'app', accountForm: false })).toBe('app');
  });

  it('is done when the wizard is finished, whatever the step', () => {
    expect(stageOf({ step: 'app', accountForm: false, finished: true })).toBe('done');
  });
});

describe('drawFirstRun', () => {
  for (const dark of [false, true]) {
    for (const [w, h] of [[520, 180], [340, 140]] as const) {
      for (const stage of STAGES) {
        it(`draws ${stage} at ${w}x${h} (${dark ? 'dark' : 'light'})`, () => {
          const yard = yardModel({ apps: [appFixture('immich')], alerts: [], summary: summary(), backups: null, offline: false, hovered: null });
          const c = fakeContext();
          expect(() => drawFirstRun(c, testFrame({ w, h, dark }), model(stage, { yard }), { yp: testPalette(dark), hour: 12 })).not.toThrow();
          expect(Object.keys(c.calls).length).toBeGreaterThan(0);
        });
      }
    }
  }

  it('grows the newest part for 900 ms, then rests', () => {
    for (const stage of ['fence', 'disks', 'reach', 'backups', 'app'] as const) {
      expect(draw(model(stage, { changedAt: 1000 }), { now: 1000 + GROW_MS / 2 }).result).toBe(true);
      expect(draw(model(stage, { changedAt: 1000 }), { now: 1000 + GROW_MS }).result).toBe(false);
    }
  });

  it('does not move the bare plot, a stage with no start, or reduced motion', () => {
    expect(draw(model('plot', { changedAt: 0 }), { now: 10 }).result).toBe(false);
    expect(draw(model('disks')).result).toBe(false);
    for (const stage of STAGES) expect(draw(model(stage, { changedAt: 0 }), { now: 10, reduced: true }).result).toBe(false);
  });

  it('draws each stage as more than the one before it', () => {
    const count = (stage: FirstRunStage) => Object.values(draw(model(stage, { disks: 3 }), { reduced: true }).c.calls).reduce((a, b) => a + b, 0);
    for (let i = 1; i < 6; i++) expect(count(STAGES[i] as FirstRunStage)).toBeGreaterThan(count(STAGES[i - 1] as FirstRunStage));
  });

  it('draws one jar per chosen disk, one to four', () => {
    expect([0, 1, 2, 3, 4, 9].map(jarCount)).toEqual([1, 1, 2, 3, 4, 4]);
    for (const [disks, jars] of [[0, 1], [2, 2], [4, 4], [7, 4]] as const) {
      const spy = vi.spyOn(thingsModule, 'jar');
      draw(model('disks', { disks }), { reduced: true });
      expect(spy).toHaveBeenCalledTimes(jars);
      spy.mockRestore();
    }
  });

  it('lowers the first container only from the app stage', () => {
    const spy = vi.spyOn(containerModule, 'container');
    draw(model('backups'), { reduced: true });
    expect(spy).not.toHaveBeenCalled();
    draw(model('app'), { reduced: true });
    expect(spy).toHaveBeenCalledTimes(1);
  });
});

describe('FirstRunPicture', () => {
  it('is a 180 px decoration on desktop and 140 px on a phone', () => {
    globalThis.__media = () => false;
    const desktop = render(<FirstRunPicture stage="plot" disks={1} app={null} />);
    const box = desktop.container.firstElementChild as HTMLElement;
    expect(box).toHaveAttribute('aria-hidden', 'true');
    expect(box.className).toContain('h-[180px]');
    desktop.unmount();
    globalThis.__media = (q) => q.includes('max-width');
    const phone = render(<FirstRunPicture stage="plot" disks={1} app={null} />);
    expect((phone.container.firstElementChild as HTMLElement).className).toContain('h-[140px]');
  });
});
