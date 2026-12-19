/**
 * @file drawWays.ts
 * @description The ways into the yard, drawn still: one small diorama per way (the cottage for home, the hill with its tunnel portal for the tailnet, the road with the boom gate and the certificate light for the public way). A way that is off is greyed as a whole. Nothing moves except the gate light's renewal flash, so every draw returns false otherwise.
 * Used by: pictures/network/WayCanvas.
 */
import { Clay, type ClayPalette } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { outlineOf, fitTo, type Outline } from '@frameer/clay/fit';
import { mix } from '@frameer/icons/palette';
import { eventProgress } from '@/pictures/kit/motion';
import { rgbOf, yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { STAMP_MS } from './stamp';
import type { WayName, WaysModel } from './model';
import { houseScene } from './house';
import { gateScene, tunnelScene } from './pieces';
import type { Tone } from './scenery';

/** How far a way that is off is pulled toward the greys. */
const GREY = 0.65;

const toneFor = (yp: YardPalette, on: boolean): Tone => (on ? (c) => c : (c) => mix(c, yp.g[3], GREY));

/** One way's diorama, open or not; returns where the gate's light is (the other ways have none). */
function scene(K: Clay, yp: YardPalette, way: WayName, on: boolean, cert: WaysModel['cert']): readonly [number, number, number] | null {
  const tone = toneFor(yp, on);
  if (way === 'home') houseScene(K, yp, tone, on);
  else if (way === 'tailnet') tunnelScene(K, yp, tone, on);
  else return gateScene(K, yp, tone, on, on ? cert : null);
  return null;
}

/** Each picture is fitted to what it draws when open (the larger of its two states), so it does not jump when a way opens. */
const outlines = new Map<string, Outline>();
function outline(key: string, pal: ClayPalette, draw: (K: Clay) => void): Outline {
  const known = outlines.get(key);
  if (known) return known;
  const o = outlineOf(draw, pal);
  outlines.set(key, o);
  return o;
}

/**
 * One way in as a small picture; `m` says whether it is open and, for the public gate, the light of its certificate.
 * `stamp` is the `frame.now` at which a renewal was first drawn: the light flashes once for 600 ms from there. True only while it flashes.
 */
export function drawWay(c: CanvasRenderingContext2D, frame: ClayFrame, way: WayName, m: WaysModel, stamp: number | null = null): boolean {
  const yp = yardPalette(frame.pal);
  const box = outline(way, frame.pal, (K) => scene(K, yp, way, true, 'ok'));
  const f = fitTo(box, frame.w, frame.h, 0.03);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  const on = m[way] === 'on';
  const light = scene(K, yp, way, on, m.cert);
  if (!light || !on || !m.cert) return false;
  // The flash goes past the lamp's own halo (which stops at full): a second, wider glow that swells to its peak and back.
  const p = stamp === null ? 1 : eventProgress(stamp, frame.now, STAMP_MS, frame.reduced);
  if (p >= 1) return false;
  K.glow(...light, 0.45 * K.s, rgbOf(yp[m.cert], frame.pal.warm), 0.6 * Math.sin(p * Math.PI));
  return true;
}
