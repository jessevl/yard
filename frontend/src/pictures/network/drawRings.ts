/**
 * @file drawRings.ts
 * @description The rings of reach, in clay. The yard's server stands on a raised green disc, home and away, with a puck in its app's colour for every route; around it lies the wider orange ring of the internet, with the pucks of the routes that are public on a dashed path. With nothing public the outer ring is grey and empty. Still: it repaints only when the routes or their colours change.
 * Used by: pictures/network/RingsCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitTo, outlineOf, type Outline } from '@frameer/clay/fit';
import { mix } from '@frameer/icons/palette';
import { server } from '@/pictures/kit/machines';
import { appColour, yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { sub } from '@frameer/clay/shapes';
import type { RingsModel } from './model';
import { grassOf } from './scenery';

/** The internet ring's outer edge, the home disc's edge, and the paths the pucks stand on. */
const R_OUT = 1.7;
const R_IN = 1.05;
const PATH_IN = 0.72;
const PATH_OUT = 1.38;
const DISC_H = 0.12;
/** At most this many pucks per ring; the page's list carries the rest. */
export const MAX_IN = 10;
export const MAX_OUT = 8;

export interface Puck {
  x: number;
  y: number;
  colour: RingsModel['routes'][number]['colour'];
  public: boolean;
}

/** Where each route's puck stands: home-and-away routes evenly round the inner path, public ones round the outer, the first in front. */
export function pucksOf(m: RingsModel): Puck[] {
  const place = (list: RingsModel['routes'], r: number, max: number) => {
    const shown = list.slice(0, max);
    return shown.map((route, i) => {
      const a = Math.PI / 4 + (2 * Math.PI * i) / shown.length;
      return { x: Math.cos(a) * r, y: Math.sin(a) * r, colour: route.colour, public: route.public };
    });
  };
  return [...place(m.routes.filter((r) => !r.public), PATH_IN, MAX_IN), ...place(m.routes.filter((r) => r.public), PATH_OUT, MAX_OUT)];
}

/** In front of the middle: drawn after what stands there. */
const front = (p: Puck) => p.x + p.y > 0;

function puck(K: Clay, p: Puck, z: number, yp: YardPalette): void {
  K.shadow(p.x, p.y, z, 0.13, 0.16);
  K.cyl(p.x, p.y, z, 0.11, 0.09, appColour(p.colour, yp));
}

function rings(K: Clay, yp: YardPalette, m: RingsModel): void {
  const g = yp.g;
  const c = K.c;
  const pucks = pucksOf(m);
  const open = pucks.some((p) => p.public);
  const internet = open ? (yp.dark ? mix(yp.hue.orange.mid, g[3], 0.5) : mix(yp.hue.orange.fill, yp.hue.orange.mid, 0.3)) : yp.dark ? g[3] : mix(g[1], g[2], 0.5);
  const path = open ? yp.hue.orange.mid : g[4];

  // The internet ring, its dashed path, and the public pucks behind the home disc.
  K.cyl(0, 0, -0.1, R_OUT, 0.1, internet);
  c.save();
  c.setLineDash([3, 4]);
  K.ring(0, 0, 0.002, PATH_OUT, path, 1.2, 0.8);
  c.restore();
  for (const p of pucks) if (p.public && !front(p)) puck(K, p, 0, yp);

  // Home and away: the raised green disc with its path, the pucks behind the server, the server, then the rest.
  const grass = grassOf(yp);
  K.cyl(0, 0, 0, R_IN, DISC_H, grass);
  K.ring(0, 0, DISC_H + 0.002, PATH_IN, mix(grass, yp.dark ? g[2] : g[0], 0.5), 1, 0.8);
  for (const p of pucks) if (!p.public && !front(p)) puck(K, p, DISC_H, yp);
  const k = 0.55;
  server(sub(K, -0.31 * k, -0.475 * k, DISC_H, k), 0, 0, 0, yp, { state: 'ok' });
  for (const p of pucks) if (!p.public && front(p)) puck(K, p, DISC_H, yp);
  for (const p of pucks) if (p.public && front(p)) puck(K, p, 0, yp);
}

/** Fitted once to the rings themselves (pucks never reach past the outer edge), so the picture does not move as routes change. */
let fitted: Outline | null = null;

export function drawRings(c: CanvasRenderingContext2D, frame: ClayFrame, m: RingsModel): boolean {
  const yp = yardPalette(frame.pal);
  fitted ??= outlineOf((K) => rings(K, yp, { routes: [] }), frame.pal);
  const f = fitTo(fitted, frame.w, frame.h, 0.04);
  rings(new Clay(c, f.ox, f.oy, f.s, frame.pal), yp, m);
  return false;
}
