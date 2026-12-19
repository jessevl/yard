/**
 * @file trees.ts
 * @description One small tree per full 30 days the box has been up since its last boot, at most five, along the yard's left edge outside the fence. A reboot clears them: the model counts from the host's uptime, so there is nothing to remember here. Still: trees never move.
 * Used by: pictures/yard/drawYard.ts.
 */
import { cone } from '@frameer/clay/shapes';
import { YD } from '../layout';
import type { LayerArgs } from './types';

/** Where the row of trees stands: just outside the fence, from behind the back-left floodlight to short of the front corner (which would push the picture's bounds). */
const X = -0.34;
const Y0 = 0.5;
const Y1 = YD - 1.1;

/** The y of tree `i` of `n`, evenly spaced along the edge. */
export function treeY(i: number, n: number): number {
  return Y0 + ((i + 0.5) * (Y1 - Y0)) / n;
}

/** Draws the trees at the yard's edge (called after the ground, before the fence), back to front. */
export function drawTrees(a: LayerArgs): void {
  const n = Math.max(0, Math.min(5, a.model.trees));
  const { K, yp } = a;
  for (let i = 0; i < n; i++) {
    const y = treeY(i, n);
    K.shadow(X + 0.05, y + 0.05, 0, 0.22, 0.12);
    K.cyl(X, y, 0, 0.035, 0.22, yp.g[5]);
    cone(K, X, y, 0.18, 0.17, 0.5, yp.hue.green.mid);
  }
}
