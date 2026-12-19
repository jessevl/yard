/**
 * @file lights.ts
 * @description The yard's floodlight: a light on a pole whose strength the caller sets (so lights can fade in). Which part of the evening it is (`lateOf`) and the dusk tint (`dusk`) are Frameer's (`@frameer/clay/draw`).
 * Used by: the yard's floodlights layer (yard/layers/floodlights.ts).
 */
import type { Clay } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import type { YardPalette } from './palette';

/** A floodlight on a pole at (x, y); `on` (0..1) is how far it has come on. */
export function floodlight(K: Clay, x: number, y: number, yp: YardPalette, on: number): void {
  const k = Math.max(0, Math.min(1, on));
  K.line([x, y, 0], [x, y, 1.3], yp.g[6], 1.6);
  K.sphere(x, y, 1.32, 0.07, mix(yp.g[5], mix(yp.lit, '#FFFFFF', 0.5), k));
  if (k <= 0) return;
  K.glow(x, y, 0.1, 1.3 * K.s, K.pal.warm, 0.28 * k);
  K.glow(x, y, 1.32, 0.35 * K.s, K.pal.warm, 0.6 * k);
}
