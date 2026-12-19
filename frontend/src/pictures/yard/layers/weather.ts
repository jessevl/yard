/**
 * @file weather.ts
 * @description Weather over what needs a look: a small cloud over each problem of the yard (at most three, worst first). A `warn` is a light cloud with a small orange lamp under it; a `bad` is a darker cloud with rain, which falls for 6 s from the first frame that shows it and then rests as still streaks (a lasting state moves once, then holds). With reduced motion the streaks are still. The cloud itself is exported so an app's own bay can wear the same weather.
 * Used by: pictures/yard/drawYard.ts, pictures/bay/drawAppBay.ts.
 */
import { hash, type Clay } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import { REST_MS } from '../../kit/motion';
import type { YardPalette } from '../../kit/palette';
import { lamp } from '../../kit/pieces';
import { cloud } from '../../kit/things';
import { OFFICE, SLOTS } from '../layout';
import type { LayerArgs } from './types';

export type WeatherLevel = 'warn' | 'bad';
export interface Spot {
  x: number;
  y: number;
  z: number;
}

const STREAKS = 9;
const FALL_MS = 700;

/** Where a problem's cloud hangs: above the bay's top container, or above the office. */
export function problemSpot(bays: LayerArgs['model']['bays'], target: string): Spot | null {
  if (target === 'office') return { x: OFFICE.x + 0.3, y: OFFICE.y + 0.45, z: 2.0 };
  const slot = bays.findIndex((b) => b?.slug === target);
  const at = SLOTS[slot];
  return at ? { x: at[0] + 0.55, y: at[1] + 0.5, z: 2.1 } : null;
}

/**
 * One cloud with its sign: the orange lamp under a light cloud, or rain under a dark one.
 * `since` is the `frame.now` at which the rain was first drawn (null: not asked yet). Returns true while the rain still falls.
 */
export function weatherCloud(K: Clay, yp: YardPalette, at: Spot, level: WeatherLevel, since: number | null, now: number, reduced: boolean): boolean {
  const rain = level === 'bad';
  const elapsed = since === null ? REST_MS : now - since;
  const falling = rain && !reduced && elapsed < REST_MS;
  if (rain) {
    const stroke = mix(yp.hue.blue.mid, yp.g[4], 0.3);
    for (let i = 0; i < STREAKS; i++) {
      const f = falling ? (elapsed / FALL_MS + hash(i)) % 1 : hash(i);
      const dx = (hash(i * 3) - 0.5) * 0.7;
      const dy = (hash(i * 5) - 0.5) * 0.5;
      K.line([at.x + dx, at.y + dy, at.z - 0.15 - f * 1.3], [at.x + dx, at.y + dy, at.z - 0.3 - f * 1.3], stroke, 1.2);
    }
  }
  K.c.globalAlpha = 0.95;
  cloud(K, at.x, at.y, at.z, 0.62, yp, rain ? yp.g[4] : yp.g[2]);
  K.c.globalAlpha = 1;
  if (!rain) lamp(K, at.x + 0.32, at.y + 0.15, at.z - 0.12, 'warn', yp, { r: 0.18 });
  return falling;
}

/** Draws the weather over what needs a look (after the gate, before the dusk tint). Returns true while some rain falls. */
export function drawWeather(a: LayerArgs): boolean {
  let moving = false;
  for (const p of a.model.problems) {
    const at = problemSpot(a.model.bays, p.target);
    if (!at) continue;
    const since = p.level === 'bad' ? a.seen(`rain:${p.target}`) : null;
    if (weatherCloud(a.K, a.yp, at, p.level, since, a.frame.now, a.frame.reduced)) moving = true;
  }
  return moving;
}
