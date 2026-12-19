/**
 * @file drawCleanup.ts
 * @description The space you freed, carried off: crates sit on a slab, hop onto a van one after the other, and the van drives out of the picture, 3 s in all, once. After that, and with reduced motion, the slab is clear and the van gone. It returns true only while the 3 s play; the words ("Freed 4.2 GB") are the dialog's.
 * Used by: pictures/cleanup/CleanupCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { van } from '@/pictures/kit/machines';
import { easeInOut, eventProgress } from '@/pictures/kit/motion';
import { yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { container, ground } from '@/pictures/kit/pieces';

/** The whole event: crates hop on for the first 1.4 s, the van drives out for the rest. */
export const CARRY_MS = 3000;
const LOAD_MS = 1400;
const HOP_MS = 400;
const SLAB = { w: 3.2, d: 1.5 } as const;
const VAN = { x: 1.85, y: 0.5, gone: 5.4 } as const;
const BOUNDS: Bounds3 = { minX: 0, maxX: 4.3, minY: 0, maxY: SLAB.d, minZ: 0, maxZ: 1.6 };

const crateAt = (i: number): [number, number, number] => [0.15 + i * 0.3, 0.95, 0];
/** Where crate `i` sits on the van's bed, with the van at x `vx`. */
const onVan = (i: number, vx: number): [number, number, number] => [vx + 0.05 + (i % 2) * 0.3, VAN.y + 0.05, 0.58 + Math.floor(i / 2) * 0.24];

const crateColour = (i: number, yp: YardPalette) => mix(yp.g[3 + (i % 3)] ?? yp.g[4], yp.g[2], 0.15);

/** `crates` (0 to 5) are carried away. `start` is the `frame.now` the picture first showed; without it the event starts on this frame. */
export function drawCleanup(c: CanvasRenderingContext2D, frame: ClayFrame, crates: number, start: number | null = null): boolean {
  const yp = yardPalette(frame.pal);
  const f = fitBox(BOUNDS, frame.w, frame.h);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  ground(K, 0, 0, SLAB.w, SLAB.d, yp);
  const p = eventProgress(start ?? frame.now, frame.now, CARRY_MS, frame.reduced);
  if (p >= 1) return false;

  const ms = p * CARRY_MS;
  const driveP = easeInOut(Math.max(0, Math.min(1, (ms - LOAD_MS) / (CARRY_MS - LOAD_MS))));
  const vx = VAN.x + (VAN.gone - VAN.x) * driveP;
  van(K, vx, VAN.y, 0, yp, { body: yp.g[0] });

  const n = Math.max(0, Math.min(5, crates));
  const draw = (i: number, at: readonly [number, number, number]) => container(K, at[0], at[1], at[2], 0.28, crateColour(i, yp), yp, { d: 0.36, h: 0.24, decal: false });
  for (let i = 0; i < n; i++) {
    const hop = Math.max(0, Math.min(1, (ms - (i * (LOAD_MS - HOP_MS)) / Math.max(1, n - 1)) / HOP_MS));
    const from = crateAt(i);
    const to = onVan(i, vx);
    if (hop <= 0) draw(i, from);
    else if (hop >= 1) draw(i, to);
    else {
      const k = easeInOut(hop);
      // The van has not moved while the crates hop on (it leaves after LOAD_MS), so the target is its start.
      const dest = onVan(i, VAN.x);
      draw(i, [from[0] + (dest[0] - from[0]) * k, from[1] + (dest[1] - from[1]) * k, from[2] + (dest[2] - from[2]) * k + Math.sin(k * Math.PI) * 0.3]);
    }
  }
  return true;
}
