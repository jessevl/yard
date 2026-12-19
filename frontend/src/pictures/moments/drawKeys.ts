/**
 * @file drawKeys.ts
 * @description The keycaps over the shortcuts sheet: three clay keys, `g`, `a` and `?`, on a tray. The glyphs are the one place a picture draws text, because a key is its letter; the sheet's table carries the same shortcuts in words. Still.
 * Used by: pictures/moments/SimpleCanvases.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { yardPalette, type YardPalette } from '../kit/palette';

export const KEYS: ReadonlyArray<readonly [string, number]> = [
  ['g', -0.72],
  ['a', 0],
  ['?', 0.72],
];
const BOUNDS: Bounds3 = { minX: -1.15, maxX: 1.15, minY: -0.55, maxY: 0.55, minZ: 0, maxZ: 0.5 };

export function drawKeys(c: CanvasRenderingContext2D, frame: ClayFrame): boolean {
  const yp: YardPalette = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const g = yp.g;
  const { ox, oy, s } = fitBox(BOUNDS, frame.w, frame.h, 8);
  const K = new Clay(c, ox, oy, s, yp);
  K.shadow(0, 0, 0, 1.4, 0.16);
  K.box(-1.15, -0.55, 0, 2.3, 1.1, 0.12, g[4]);
  for (const [glyph, x] of KEYS) {
    K.box(x - 0.3, -0.3, 0.12, 0.6, 0.6, 0.22, g[1]);
    const [lx, ly] = K.p(x, 0, 0.35);
    c.fillStyle = g[6];
    c.font = `600 ${Math.max(8, 0.32 * s)}px "Geist Variable", ui-sans-serif, system-ui, sans-serif`;
    c.textAlign = 'center';
    c.fillText(glyph, lx, ly + 0.08 * s);
    c.textAlign = 'start';
  }
  return false;
}
