/**
 * @file fakeContext.ts
 * @description Test-only helpers for drawing modules: a recording 2D context (counts every method call; gradients have `addColorStop`) and a Yard palette built from the real token values, light or dark. Never imported from app code, so the build leaves it out.
 * Based on Drift's `scenes.test.ts`.
 * Used by: the tests of every scene in src/pictures.
 */
import { paletteFrom } from '@frameer/clay/clayPalette';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { yardPaletteFrom, type YardPalette } from '../palette';

export type FakeContext = CanvasRenderingContext2D & { calls: Record<string, number> };

/** A context that draws nothing and counts calls by method name (`ctx.calls.fill`, `ctx.calls.ellipse`, …). */
export function fakeContext(): FakeContext {
  const calls: Record<string, number> = {};
  const gradient = { addColorStop: () => undefined };
  const state: Record<string | symbol, unknown> = {};
  return new Proxy(state, {
    get: (target, key) => {
      if (key === 'calls') return calls;
      if (key === 'canvas') return { width: 400, height: 300 };
      if (key === 'measureText') return () => ({ width: 10 });
      if (key === 'createLinearGradient' || key === 'createRadialGradient') {
        return () => {
          calls[key] = (calls[key] ?? 0) + 1;
          return gradient;
        };
      }
      if (key in target) return target[key];
      if (typeof key === 'symbol') return undefined;
      return () => {
        calls[key] = (calls[key] ?? 0) + 1;
      };
    },
    set: (target, key, value) => {
      target[key] = value;
      return true;
    },
  }) as unknown as FakeContext;
}

const LIGHT: Record<string, string> = {
  '--clay-0': '#FFFFFF', '--clay-1': '#F7F5F2', '--clay-2': '#EDEAE5', '--clay-3': '#E0DBD3', '--clay-4': '#CAC3B9',
  '--clay-5': '#A39C92', '--clay-6': '#77716A', '--clay-7': '#4A4642', '--clay-8': '#2A2725',
  '--coral': '#E8705F', '--coral-strong': '#C9503F', '--clay-coral-light': '#F4A595', '--clay-shade': '60, 40, 20', '--clay-warm': '255, 176, 128',
  '--clay-top': '0.42', '--clay-side': '0.1',
  '--hue-gray-fill': '#EFEDEA', '--hue-gray-stroke': '#8C857D', '--hue-brown-fill': '#F2E6DC', '--hue-brown-stroke': '#A0714F',
  '--hue-orange-fill': '#FCE6D3', '--hue-orange-stroke': '#D9772B', '--hue-yellow-fill': '#FBF0C4', '--hue-yellow-stroke': '#C99A06',
  '--hue-green-fill': '#DDF0E1', '--hue-green-stroke': '#3E9A5B', '--hue-teal-fill': '#D6EFEE', '--hue-teal-stroke': '#2A9690',
  '--hue-blue-fill': '#DCE8F7', '--hue-blue-stroke': '#3F7FD1', '--hue-purple-fill': '#E7E1F7', '--hue-purple-stroke': '#7F62D1',
  '--hue-pink-fill': '#F8DFEA', '--hue-pink-stroke': '#CF5C8E', '--hue-red-fill': '#F9DEDB', '--hue-red-stroke': '#CC4B3E',
};

const DARK: Record<string, string> = {
  ...LIGHT,
  '--clay-0': '#6A625E', '--clay-1': '#5A5350', '--clay-2': '#4C4644', '--clay-3': '#403B39', '--clay-4': '#36312F',
  '--clay-5': '#2D2927', '--clay-6': '#242120', '--clay-7': '#1A1817', '--clay-8': '#100F0E',
  '--clay-coral-light': '#F39A8A', '--clay-shade': '0, 0, 0', '--clay-warm': '255, 160, 112', '--clay-top': '0.16', '--clay-side': '0.3',
  '--hue-gray-fill': '#2A2725', '--hue-gray-stroke': '#A59E96', '--hue-brown-fill': '#33281F', '--hue-brown-stroke': '#C29372',
  '--hue-orange-fill': '#3A2618', '--hue-orange-stroke': '#EE9A55', '--hue-yellow-fill': '#3A3216', '--hue-yellow-stroke': '#E3BE3C',
  '--hue-green-fill': '#1D3224', '--hue-green-stroke': '#6CC48A', '--hue-teal-fill': '#173332', '--hue-teal-stroke': '#5CC2BB',
  '--hue-blue-fill': '#1C2A3D', '--hue-blue-stroke': '#78A9EE', '--hue-purple-fill': '#2A2340', '--hue-purple-stroke': '#A68DF0',
  '--hue-pink-fill': '#3A2030', '--hue-pink-stroke': '#EC8DB6', '--hue-red-fill': '#3B1F1C', '--hue-red-stroke': '#EE8378',
};

/** The Yard palette with the real token values of the light or dark theme (tokens.css, hues.css). */
export function testPalette(dark = false): YardPalette {
  const map = dark ? DARK : LIGHT;
  const read = (name: string) => map[name] ?? '';
  return yardPaletteFrom(read, paletteFrom(read, dark));
}

/** A frame for a draw function: still by default; set `now` and `t` to play an event. */
export function testFrame(o: Partial<Omit<ClayFrame, 'pal'>> & { dark?: boolean } = {}): ClayFrame {
  const { dark = false, ...rest } = o;
  return { w: 400, h: 300, t: 0, now: 0, reduced: false, pal: testPalette(dark), ...rest };
}
