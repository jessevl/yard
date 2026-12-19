/**
 * @file drawTrip.ts
 * @description The trip of a copy: a road from the box past a disk to the off-site depot. While a run is going the van loops along it; after a failure it drives out, stops short with its hazards on, keeps them bright for a few seconds and then rests with a steady glow. Everything else is still. Reduced motion shows the van at its stop.
 * Used by: pictures/backups/TripCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { fitBox } from '@frameer/clay/fit';
import { server, van } from '@/pictures/kit/machines';
import { easeInOut, REST_MS } from '@/pictures/kit/motion';
import { yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { ghost, lamp } from '@/pictures/kit/pieces';
import { sub } from '@frameer/clay/shapes';
import { cloud } from '@/pictures/kit/things';

export interface TripModel {
  /** The last run failed (and none is going): the van stops short. */
  failed: boolean;
  /** A disk is attached to take a copy (else a dashed outline on its stand). */
  disk: boolean;
}

/** One lap of a run, and the pause before the van sets out again. */
export const LAP_MS = 9000;
export const PAUSE_MS = 1500;
/** Where the van stops after a failure, and the road's ends. */
export const STOP_AT = 3.4;
const X0 = -0.2;
const X1 = 4.7;

/** How long the failed van takes to reach its stop. */
export const FAIL_TRAVEL_MS = LAP_MS / 1.4;

export function vanX(m: TripModel, elapsed: number, reduced: boolean): { x: number; hazard: number; moving: boolean } {
  if (m.failed) {
    if (reduced) return { x: X0 + STOP_AT + 0.2, hazard: 0.5, moving: false };
    const p = Math.max(0, elapsed) / LAP_MS;
    const x = X0 + Math.min(STOP_AT + 0.2, easeInOut(Math.min(1, p * 1.4)) * (STOP_AT + 0.2));
    const bright = elapsed < FAIL_TRAVEL_MS + REST_MS;
    return { x, hazard: bright ? 1 : 0.5, moving: bright };
  }
  if (reduced) return { x: X1, hazard: 0, moving: false };
  const p = Math.min(1, (Math.max(0, elapsed) % (LAP_MS + PAUSE_MS)) / LAP_MS);
  return { x: X0 + easeInOut(p) * (X1 - X0), hazard: 0, moving: true };
}

/** Draws the road and what stands on it; `seen` is the `frame.now` at which this run (or failure) was first drawn. Returns true while the van moves. */
export function drawTrip(c: CanvasRenderingContext2D, frame: ClayFrame, m: TripModel, seen: number | null): boolean {
  const yp = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const g = yp.g;
  const f = fitBox({ minX: -0.45, maxX: 5.9, minY: 0, maxY: 1.7, minZ: 0, maxZ: 1.7 }, frame.w, frame.h, 8);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  K.poly([[-0.4, 1.0, 0], [5.6, 1.0, 0], [5.6, 1.6, 0], [-0.4, 1.6, 0]], mix(g[2], g[3], 0.5));
  for (let x = 0; x < 5.4; x += 0.5) K.line([x, 1.3, 0.003], [x + 0.25, 1.3, 0.003], g[1], 1.4);
  server(sub(K, -0.3, 0.05, 0, 0.7), 0, 0, 0, yp, { state: m.failed ? 'warn' : 'ok', mode: 'problems' });
  K.box(2.2, 0.2, 0, 0.7, 0.55, 0.3, g[2]);
  if (m.disk) {
    K.box(2.3, 0.3, 0.3, 0.5, 0.32, 0.14, g[6]);
    lamp(K, 2.82, 0.47, 0.37, 'ok', yp, { r: 0.18, mode: 'problems' });
  } else {
    ghost(K, 2.3, 0.3, 0.3, 0.5, yp, 0.32, 0.14);
  }
  K.box(4.6, 0.15, 0, 0.8, 0.65, 0.42, g[1]);
  cloud(K, 5.0, 0.45, 1.05, 0.9, yp);
  lamp(K, 5.45, 0.5, 0.3, m.failed ? 'bad' : 'ok', yp, { r: 0.22, mode: 'problems' });
  const v = vanX(m, seen === null ? 0 : frame.now - seen, frame.reduced);
  van(K, v.x, 1.08, 0, yp, { hazard: m.failed ? v.hazard : 0 });
  return v.moving;
}
