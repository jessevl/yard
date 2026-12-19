/**
 * @file drawStacking.ts
 * @description The start screen's picture: two containers stacked on a slab and a third dropping onto them every 1.6 s while Yard starts. The drop is an event that ends when loading ends (the screen goes away), so it returns true while it plays; with reduced motion the stack is complete and the draw returns false.
 * Used by: pictures/loading/StackingCanvas.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '../kit/container';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { appColour, yardPalette, type YardPalette } from '../kit/palette';
import { ground } from '../kit/pieces';

/** One drop takes this long, then the next container comes. */
export const DROP_MS = 1600;

/** The slab and the highest the dropping container starts (0.92 + 1.2 + its height). */
const BOUNDS: Bounds3 = { minX: -0.9, maxX: 0.9, minY: -0.6, maxY: 0.6, minZ: -0.2, maxZ: 2.6 };

/** Where the third container is: resting at 0.92, or higher while it drops in the first 0.625 of each cycle. */
export function dropHeight(now: number, reduced: boolean): number {
  const f = reduced ? 1 : (now / DROP_MS) % 1;
  return 0.92 + Math.max(0, 1 - f * 1.6) * 1.2;
}

export function drawStacking(c: CanvasRenderingContext2D, frame: ClayFrame): boolean {
  const yp: YardPalette = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const { ox, oy, s } = fitBox(BOUNDS, frame.w, frame.h, 8);
  const K = new Clay(c, ox, oy, s, frame.pal);
  ground(K, -0.9, -0.6, 1.8, 1.2, yp);
  container(K, -0.48, -0.23, 0, 0.95, appColour('blue', yp), yp);
  container(K, -0.48, -0.23, 0.46, 0.95, appColour('teal', yp), yp);
  container(K, -0.48, -0.23, dropHeight(frame.now, frame.reduced), 0.95, appColour('orange', yp), yp);
  return !frame.reduced;
}
