/**
 * @file house.ts
 * @description The home way: a cottage on its grass tile, with a gable roof, a chimney, a door and two windows that are lit warm while the way is open. Off, everything greys and the windows go dark.
 * Used by: pictures/network/drawWays.ts.
 */
import type { Clay } from '@frameer/clay/clay';
import { material } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import type { YardPalette } from '@/pictures/kit/palette';
import { tile, type Tone } from './scenery';

/** The house's tile, half-sizes along x and y. */
export const HOUSE_TILE = { hw: 0.7, hd: 0.62 };

/** The cottage on its tile, centred on (0, 0). `lit` lights the windows. */
export function houseScene(K: Clay, yp: YardPalette, tone: Tone, lit: boolean): void {
  const g = yp.g;
  const dark = yp.dark;
  tile(K, 0, 0, HOUSE_TILE.hw, HOUSE_TILE.hd, yp, tone);
  const x = -0.45;
  const y = -0.4;
  const w = 0.85;
  const d = 0.58;
  const h = 0.44;
  const r = 0.34;
  const e = 0.07;
  const ym = y + d / 2;

  const wall = tone(dark ? mix(g[1], yp.hue.yellow.mid, 0.3) : mix(g[0], yp.hue.yellow.fill, 0.45));
  K.shadow(x + w / 2, y + d / 2, 0, 0.45, 0.14);
  K.box(x, y, 0, w, d, h, wall);

  // The roof: back slope (its eave on the wall line, so it does not show past the gable), gable, front slope, a light ridge, then the chimney.
  const m = material(tone(mix(yp.hue.orange.mid, yp.hue.red.mid, 0.35)), K.pal);
  K.poly([[x - e, y, h + 0.02], [x + w + e, y, h + 0.02], [x + w + e, ym, h + r], [x - e, ym, h + r]], mix(m.t, m.r, 0.35));
  K.poly([[x + w, y, h], [x + w, y + d, h], [x + w, ym, h + r]], material(wall, K.pal).r);
  const t = 0.045;
  const under = mix(m.r, g[7], 0.25);
  K.poly([[x + w + e, y, h + 0.02], [x + w + e, ym, h + r], [x + w + e, y + d + e, h], [x + w + e, y + d + e, h - t], [x + w + e, ym, h + r - t], [x + w + e, y, h + 0.02 - t]], under);
  K.poly([[x - e, y + d + e, h], [x + w + e, y + d + e, h], [x + w + e, ym, h + r], [x - e, ym, h + r]], m.l);
  K.line([x - e, ym, h + r], [x + w + e, ym, h + r], m.e, Math.max(1.2, K.s * 0.02));
  // The chimney stands on the front slope: its faces start where they meet the roof.
  const slope = (yy: number) => h + r * ((y + d + e - yy) / (d / 2 + e));
  const brick = material(tone(mix(yp.hue.red.mid, yp.hue.brown.mid, 0.45)), K.pal);
  const xa = x + w - 0.28;
  const xb = xa + 0.13;
  const y0 = ym + 0.04;
  const y1 = y0 + 0.12;
  const top = h + r + 0.1;
  K.poly([[xa, y1, slope(y1)], [xb, y1, slope(y1)], [xb, y1, top], [xa, y1, top]], brick.l);
  K.poly([[xb, y0, slope(y0)], [xb, y1, slope(y1)], [xb, y1, top], [xb, y0, top]], brick.r);
  K.poly([[xa, y0, top], [xb, y0, top], [xb, y1, top], [xa, y1, top]], brick.t);

  // The door and a window on the front, one window on the gable side.
  const fy = y + d + 0.003;
  const fx = x + w + 0.003;
  const glass = lit ? mix(yp.lit, g[0], dark ? 0.1 : 0.3) : tone(dark ? g[6] : g[5]);
  K.poly([[x + 0.13, fy, 0], [x + 0.3, fy, 0], [x + 0.3, fy, 0.3], [x + 0.13, fy, 0.3]], tone(yp.hue.teal.mid));
  K.poly([[x + 0.46, fy, 0.17], [x + 0.7, fy, 0.17], [x + 0.7, fy, 0.34], [x + 0.46, fy, 0.34]], glass);
  K.poly([[fx, ym - 0.11, 0.17], [fx, ym + 0.11, 0.17], [fx, ym + 0.11, 0.34], [fx, ym - 0.11, 0.34]], glass);
  if (lit) {
    K.glow(x + 0.58, fy, 0.26, 0.32 * K.s, K.pal.warm, 0.28);
    K.glow(fx, ym, 0.26, 0.32 * K.s, K.pal.warm, 0.24);
  }
}
