/**
 * @file kit.test.ts
 * @description Tests of the kit's pure parts: the palette and app colours, the steps, the fit, the clocks and the bay model.
 * Used by: the test run.
 */
import { describe, expect, it } from 'vitest';
import type { App, AppState } from '@/api';
import { fitBox } from '@frameer/clay/fit';
import { HUE_NAMES } from '@frameer/lib/hues';
import { bayOf, bayState } from './model';
import { BEAT_MS, beat, easeInOut, eventProgress } from './motion';
import { appColour, colourKeyOf, rgbOf, yardPalette, forgetYardPalette } from './palette';
import { capped, fillStep, quantise, trafficStep, treesFor, warmthStep } from './steps';
import { testPalette } from './test/fakeContext';

describe('palette', () => {
  it('gives status strokes, lamp light and calm mids from the tokens', () => {
    const yp = testPalette(false);
    expect(yp.ok).toBe(yp.hue.green.stroke);
    expect(yp.warn).toBe(yp.hue.orange.stroke);
    expect(yp.bad).toBe(yp.hue.red.stroke);
    expect(yp.lit).toBe('rgb(255, 176, 128)');
    expect(yp.hue.blue.mid).not.toBe(yp.hue.blue.stroke);
    expect(testPalette(true).hue.blue.stroke).not.toBe(yp.hue.blue.stroke);
  });

  it('colourKeyOf gives drift for the image or the slug, else the icon hue, gray when unknown', () => {
    const app = (slug: string, image: string, hue: string) => ({ slug, image, icon: { hue } });
    expect(colourKeyOf(app('x', 'ghcr.io/jessevl/drift:1.2', 'blue'))).toBe('drift');
    expect(colourKeyOf(app('drift', 'other', 'blue'))).toBe('drift');
    expect(colourKeyOf(app('immich', 'ghcr.io/immich/server', 'purple'))).toBe('purple');
    expect(colourKeyOf(app('mystery', 'x', 'coral'))).toBe('gray');
  });

  it('appColour of drift differs from every hue mid; gray is a clay grey', () => {
    const yp = testPalette(false);
    const drift = appColour('drift', yp);
    for (const name of HUE_NAMES) if (name !== 'gray') expect(drift).not.toBe(yp.hue[name].mid);
    expect(drift).not.toBe(yp.coral);
    expect(appColour('gray', yp)).toBe(yp.g[4]);
    expect(appColour('teal', yp)).toBe(yp.hue.teal.mid);
  });

  it('reads the hue tokens of the document and keeps the frame sun on a cached palette', () => {
    forgetYardPalette();
    document.documentElement.style.setProperty('--hue-green-stroke', '#112233');
    const base = testPalette(false);
    const first = yardPalette(base);
    expect(first.hue.green.stroke).toBe('#112233');
    const sun = { up: true, f: 0.5, elev: 1, len: 0.25, dx: 0, dy: -1 };
    expect(yardPalette({ ...base, sun }).sun).toBe(sun);
    document.documentElement.style.removeProperty('--hue-green-stroke');
    forgetYardPalette();
  });

  it('rgbOf turns a hex into a triple and falls back for anything else', () => {
    expect(rgbOf('#FF8000', 'x')).toBe('255,128,0');
    expect(rgbOf('rgb(1,2,3)', '9,9,9')).toBe('9,9,9');
  });
});

describe('steps', () => {
  it('rounds to eighths', () => {
    expect(fillStep(0.61)).toBe(0.625);
    expect(fillStep(0)).toBe(0);
    expect(fillStep(1.4)).toBe(1);
    expect(fillStep(-1)).toBe(0);
    expect(fillStep(Number.NaN)).toBe(0);
  });

  it('keeps prev until the value is a quarter step past the boundary', () => {
    // Levels at 0.5 and 0.625 (eighths); the boundary is 0.5625, the hysteresis adds 1/32.
    expect(quantise(0.57, 8)).toBe(0.625);
    expect(quantise(0.57, 8, 0.5)).toBe(0.5);
    expect(quantise(0.59, 8, 0.5)).toBe(0.5);
    expect(quantise(0.6, 8, 0.5)).toBe(0.625);
    expect(quantise(0.55, 8, 0.625)).toBe(0.625);
    expect(quantise(0.52, 8, 0.625)).toBe(0.5);
  });

  it('warmth has four steps with the stated boundaries', () => {
    expect([null, 20, 35, 36, 42, 43, 50, 51].map(warmthStep)).toEqual([0, 0, 0, 1, 1, 2, 2, 3]);
  });

  it('traffic has five steps with the stated boundaries', () => {
    expect([0, -5, 1, 124_999, 125_000, 1_249_999, 1_250_000, 6_249_999, 6_250_000, 1e9].map(trafficStep)).toEqual([0, 0, 1, 1, 2, 2, 3, 3, 4, 4]);
  });

  it('trees: none at 29 days, one at 30, five at 400', () => {
    const day = 86_400;
    expect(treesFor(29 * day)).toBe(0);
    expect(treesFor(30 * day)).toBe(1);
    expect(treesFor(400 * day)).toBe(5);
    expect(treesFor(-1)).toBe(0);
  });

  it('capped holds a count to its cap', () => {
    expect(capped(9, 6)).toBe(6);
    expect(capped(-2, 6)).toBe(0);
    expect(capped(3.9, 6)).toBe(3);
  });
});

describe('fitBox', () => {
  it('fits a unit box inside 375 x 220 with the pad, centred', () => {
    const { ox, oy, s } = fitBox({ minX: 0, maxX: 1, minY: 0, maxY: 1, minZ: 0, maxZ: 1 }, 375, 220, 8);
    const cos = Math.cos(Math.PI / 6);
    const xs: number[] = [];
    const ys: number[] = [];
    for (const x of [0, 1]) for (const y of [0, 1]) for (const z of [0, 1]) {
      xs.push(ox + (x - y) * cos * s);
      ys.push(oy + ((x + y) * 0.5 - z) * s);
    }
    expect(Math.min(...xs)).toBeGreaterThanOrEqual(8 - 1e-6);
    expect(Math.max(...xs)).toBeLessThanOrEqual(375 - 8 + 1e-6);
    expect(Math.min(...ys)).toBeGreaterThanOrEqual(8 - 1e-6);
    expect(Math.max(...ys)).toBeLessThanOrEqual(220 - 8 + 1e-6);
    expect((Math.min(...xs) + Math.max(...xs)) / 2).toBeCloseTo(187.5, 5);
    expect((Math.min(...ys) + Math.max(...ys)) / 2).toBeCloseTo(110, 5);
  });

  it('is limited by the tighter side', () => {
    const wide = fitBox({ minX: 0, maxX: 5, minY: 0, maxY: 3, minZ: 0, maxZ: 2 }, 1200, 280).s;
    const narrow = fitBox({ minX: 0, maxX: 5, minY: 0, maxY: 3, minZ: 0, maxZ: 2 }, 375, 220).s;
    expect(narrow).toBeLessThan(wide);
  });
});

describe('motion', () => {
  it('beat runs 0..1..0 over one beat', () => {
    expect(beat(0)).toBeCloseTo(0, 6);
    expect(beat(BEAT_MS / 2)).toBeCloseTo(1, 6);
    expect(beat(BEAT_MS)).toBeCloseTo(0, 6);
  });

  it('easeInOut is clamped and symmetric', () => {
    expect(easeInOut(-1)).toBe(0);
    expect(easeInOut(2)).toBe(1);
    expect(easeInOut(0.5)).toBeCloseTo(0.5, 6);
  });

  it('eventProgress is 1 with reduced motion or without a start, else the clamped share', () => {
    expect(eventProgress(1000, 1100, 1000, true)).toBe(1);
    expect(eventProgress(null, 1100, 1000, false)).toBe(1);
    expect(eventProgress(1000, 1500, 1000, false)).toBeCloseTo(0.5, 6);
    expect(eventProgress(1000, 9000, 1000, false)).toBe(1);
    expect(eventProgress(1000, 500, 1000, false)).toBe(0);
  });
});

describe('model', () => {
  const app = (state: AppState, extra: Partial<App> = {}, n = 2): App =>
    ({ slug: 'immich', name: 'Immich', state, image: 'ghcr.io/immich/server', icon: { initials: 'IM', hue: 'blue' }, containers: Array.from({ length: n }, () => ({})), ...extra }) as unknown as App;

  it('maps every app state to a bay state', () => {
    const expected: Record<AppState, string> = {
      running: 'running', unhealthy: 'warn', restarting: 'warn', failed: 'failed', updating: 'busy', deploying: 'busy', removing: 'busy', stopped: 'stopped', waiting: 'warn',
    };
    for (const [state, bay] of Object.entries(expected)) expect(bayState(app(state as AppState))).toBe(bay);
  });

  it('bayOf caps containers at 4, floors at 1 and carries colour and update', () => {
    expect(bayOf(app('running', {}, 9)).containers).toBe(4);
    expect(bayOf(app('running', {}, 0)).containers).toBe(1);
    const b = bayOf(app('running', { updateAvailable: true, image: 'ghcr.io/jessevl/drift:1' }, 3));
    expect(b).toMatchObject({ slug: 'immich', name: 'Immich', colour: 'drift', containers: 3, state: 'running', update: true });
    expect(bayOf(app('running')).update).toBe(false);
  });
});
