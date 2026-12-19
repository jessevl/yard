/**
 * @file floodlights.ts
 * @description The floodlights along the fence. They are on from evening and whenever the theme is dark; when they turn on while the picture is drawn, they come on one by one, 250 ms apart, each fading in over 400 ms. With reduced motion they are simply on. The switch-on is an event, so the draw reports movement only while a light is still fading.
 * Used by: pictures/yard/drawYard.ts.
 */
import { eventProgress } from '../../kit/motion';
import { lateOf } from '@frameer/clay/draw';
import { floodlight } from '../../kit/lights';
import { GATE, LIGHTS, YD } from '../layout';
import type { LayerArgs } from './types';

/** Time between one light coming on and the next, and how long one takes to fade in. */
export const LIGHT_STEP_MS = 250;
export const LIGHT_FADE_MS = 400;

/** Back-left, back-right and front-left corners, then one beside the gate. */
const POLES: ReadonlyArray<readonly [number, number]> = [...LIGHTS, [GATE.x1 + 0.2, YD - 0.2]];

/** Draws the floodlights (after the dusk tint, so their light is not tinted). Returns true while they come on. */
export function drawFloodlights(a: LayerArgs): boolean {
  if (!lateOf(a.hour) && !a.yp.dark) return false;
  // Dark mode and evening are separate switch-ons: turning the theme dark by day lights them once, as does the evening.
  const start = a.seen(`lights:${a.yp.dark ? 'dark' : 'late'}`);
  let fading = false;
  POLES.forEach(([x, y], i) => {
    const p = eventProgress(start + i * LIGHT_STEP_MS, a.frame.now, LIGHT_FADE_MS, a.frame.reduced);
    if (p < 1) fading = true;
    floodlight(a.K, x, y, a.yp, p);
  });
  return fading;
}
