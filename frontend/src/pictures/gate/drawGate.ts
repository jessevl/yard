/**
 * @file drawGate.ts
 * @description Updates waiting at the gate: a slab of yard with two still bays behind, the gate posts, and the van outside carrying one small crate per app with an update (at most five, in the apps' colours). With none, the gate stands empty. Always still.
 * Used by: pictures/gate/GateCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '@/pictures/kit/container';
import { fitBox } from '@frameer/clay/fit';
import { van } from '@/pictures/kit/machines';
import type { BayModel } from '@/pictures/kit/model';
import { appColour, yardPalette, type ColourKey } from '@/pictures/kit/palette';
import { bay, ground } from '@/pictures/kit/pieces';

export const MAX_CRATES = 5;
const SLAB = { w: 3.4, d: 2.0 };
const GATE_X = 3.4;
const VAN = { x: 3.8, y: 1.25 };
const STILL: Omit<BayModel, 'slug' | 'name'> = { colour: 'gray', containers: 2, state: 'running', update: false };

export function drawGate(c: CanvasRenderingContext2D, frame: ClayFrame, crates: readonly ColourKey[]): boolean {
  const yp = yardPalette(frame.pal);
  // The bounds always hold the van, so the slab keeps its place whether or not updates wait.
  const f = fitBox({ minX: 0, maxX: 4.85, minY: 0, maxY: SLAB.d, minZ: 0, maxZ: 1.2 }, frame.w, frame.h);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  ground(K, 0, 0, SLAB.w, SLAB.d, yp, {});
  bay(K, 0.4, 0.3, { slug: 'left', name: '', ...STILL }, yp, { mode: 'problems' });
  bay(K, 1.9, 0.3, { slug: 'right', name: '', ...STILL }, yp, { mode: 'problems' });
  for (const y of [1.1, 1.9]) K.box(GATE_X, y, 0, 0.08, 0.08, 0.6, yp.g[5]);
  const n = Math.min(MAX_CRATES, crates.length);
  if (n > 0) {
    van(K, VAN.x, VAN.y, 0, yp);
    crates.slice(0, n).forEach((key, i) => {
      container(K, VAN.x + 0.03 + (i % 2) * 0.32, VAN.y + 0.04, 0.58 + Math.floor(i / 2) * 0.24, 0.28, appColour(key, yp), yp, { d: 0.36, h: 0.24, decal: false });
    });
  }
  return false;
}
