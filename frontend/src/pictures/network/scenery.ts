/**
 * @file scenery.ts
 * @description What the ways in stand on: a rounded grass tile with earth sides (each way is one small diorama), a stretch of road with centre dashes, and the grass colour the rings share. Every colour goes through the caller's `tone`, so a way that is off greys all of it at once.
 * Used by: pictures/network/house.ts, pictures/network/pieces.ts, pictures/network/drawRings.ts.
 */
import type { Clay } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import type { YardPalette } from '@/pictures/kit/palette';
import { extrude } from '@frameer/clay/shapes';

/** Pulls a colour toward the greys when its way is off; the identity when it is on. */
export type Tone = (colour: string) => string;

/** The corners of a rectangle around (cx, cy), half-sizes hw by hd, with its corners rounded by r. */
export function roundedRect(cx: number, cy: number, hw: number, hd: number, r: number): Array<[number, number]> {
  const out: Array<[number, number]> = [];
  const corners: Array<[number, number, number]> = [
    [cx + hw - r, cy - hd + r, -Math.PI / 2],
    [cx + hw - r, cy + hd - r, 0],
    [cx - hw + r, cy + hd - r, Math.PI / 2],
    [cx - hw + r, cy - hd + r, Math.PI],
  ];
  for (const [x, y, a0] of corners) for (let i = 0; i <= 4; i++) out.push([x + Math.cos(a0 + (i * Math.PI) / 8) * r, y + Math.sin(a0 + (i * Math.PI) / 8) * r]);
  return out;
}

export const grassOf = (yp: YardPalette) => (yp.dark ? mix(yp.hue.green.mid, yp.g[3], 0.35) : mix(yp.hue.green.fill, yp.hue.green.mid, 0.4));
const earthOf = (yp: YardPalette) => mix(yp.hue.brown.mid, yp.g[4], 0.35);
const asphaltOf = (yp: YardPalette) => (yp.dark ? mix(yp.g[2], yp.g[3], 0.5) : mix(yp.g[4], yp.g[3], 0.45));

/** A grass tile with rounded corners and earth sides, its top at z = 0. */
export function tile(K: Clay, cx: number, cy: number, hw: number, hd: number, yp: YardPalette, tone: Tone): void {
  extrude(K, roundedRect(cx, cy, hw, hd, Math.min(hw, hd) * 0.32), -0.12, 0.12, tone(earthOf(yp)), tone(grassOf(yp)));
}

/** A stretch of road from (ax, ay) to (bx, by) along x or along y, `half` wide on each side, with dashes down the middle. */
export function road(K: Clay, ax: number, ay: number, bx: number, by: number, half: number, yp: YardPalette, tone: Tone): void {
  const alongX = ay === by;
  const dx = alongX ? 0 : half;
  const dy = alongX ? half : 0;
  K.poly([[ax - dx, ay - dy, 0.002], [bx - dx, by - dy, 0.002], [bx + dx, by + dy, 0.002], [ax + dx, ay + dy, 0.002]], tone(asphaltOf(yp)));
  const n = Math.max(1, Math.floor(Math.hypot(bx - ax, by - ay) / 0.32));
  const paint = tone(yp.dark ? yp.g[5] : yp.g[0]);
  const w = Math.min(0.025, half * 0.15);
  const ox = alongX ? 0 : w;
  const oy = alongX ? w : 0;
  for (let i = 0; i < n; i++) {
    const [x0, y0] = [ax + ((bx - ax) * (i + 0.3)) / n, ay + ((by - ay) * (i + 0.3)) / n];
    const [x1, y1] = [ax + ((bx - ax) * (i + 0.7)) / n, ay + ((by - ay) * (i + 0.7)) / n];
    K.poly([[x0 - ox, y0 - oy, 0.004], [x1 - ox, y1 - oy, 0.004], [x1 + ox, y1 + oy, 0.004], [x0 + ox, y0 + oy, 0.004]], paint);
  }
}
