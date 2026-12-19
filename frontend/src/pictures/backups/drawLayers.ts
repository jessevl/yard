/**
 * @file drawLayers.ts
 * @description The restore points of a backup as layers: one thin slab each, up to twelve, paler at the bottom; the newest settles on top over under a second when a new point has just appeared. A failed last night is a dashed gap with an orange edge where its slab would be.
 * Used by: pictures/backups/LayersCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { fitBox } from '@frameer/clay/fit';
import { easeInOut, eventProgress } from '@/pictures/kit/motion';
import { yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { MAX_LAYERS, type LayersModel } from './model';

const SLAB = { w: 1.6, d: 1.2, h: 0.1, pitch: 0.12 };
const DROP = 1.2;
export const SETTLE_MS = 900;

/** Draws the stack; `landedAt` is the `frame.now` at which the newest slab appeared (null: none just did). Returns true while it settles. */
export function drawLayers(c: CanvasRenderingContext2D, frame: ClayFrame, m: LayersModel, landedAt: number | null): boolean {
  const yp = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const slots = m.points + (m.failedLast ? 1 : 0);
  const f = fitBox({ minX: 0, maxX: SLAB.w, minY: 0, maxY: SLAB.d, minZ: 0, maxZ: slots * SLAB.pitch + DROP + 0.1 }, frame.w, frame.h, 8);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  K.shadow(0.8, 0.6, 0, 1.6, 0.16);
  const progress = eventProgress(landedAt, frame.now, SETTLE_MS, frame.reduced);
  const settle = landedAt === null ? 1 : easeInOut(progress);
  let z = 0;
  for (let i = 0; i < slots; i++) {
    if (m.failedLast && i === slots - 1) {
      c.save();
      c.setLineDash([3, 3]);
      K.path([[0, SLAB.d, z], [SLAB.w, SLAB.d, z], [SLAB.w, 0, z], [SLAB.w, 0, z + SLAB.h], [0, 0, z + SLAB.h], [0, SLAB.d, z + SLAB.h]]);
      c.strokeStyle = yp.warn;
      c.lineWidth = 1.3;
      c.stroke();
      c.restore();
      break;
    }
    const newest = i === m.points - 1 && !m.failedLast;
    const dz = newest ? (1 - settle) * DROP : 0;
    K.box(0, 0, z + dz, SLAB.w, SLAB.d, SLAB.h, mix(yp.g[1], yp.hue.blue.mid, 0.12 + 0.5 * (i / Math.max(1, MAX_LAYERS))));
    z += SLAB.pitch;
  }
  return landedAt !== null && !frame.reduced && progress < 1;
}
