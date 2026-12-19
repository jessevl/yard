/**
 * @file drawFirstRun.ts
 * @description The yard that builds itself while Yard is set up. One stage per wizard step, each adding to the last: an empty plot with the box's dashed outline; the fence rises and the box is set down; a jar for each chosen disk (up to four) arrives; the gate and a road out; the backup van parks by the gate; the first container is lowered in the chosen app's colour (Drift's coral); finished, the real yard. The newest part grows in over 900 ms from the stage's change; reduced motion draws every stage complete. It returns true only while that growth plays.
 * Used by: pictures/firstrun/FirstRunCanvas.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { server, van } from '../kit/machines';
import { easeInOut, eventProgress } from '../kit/motion';
import { appColour, yardPalette, type ColourKey, type YardPalette } from '../kit/palette';
import { container, fence, gatePosts, ghost, ground, lamp } from '../kit/pieces';
import { sub } from '@frameer/clay/shapes';
import { jar } from '../kit/things';
import { drawYard, type DrawYardOptions } from '../yard/drawYard';
import type { YardModel } from '../yard/model';
import { stageIndex, type FirstRunStage } from './stage';

export const GROW_MS = 900;
export const MAX_JARS = 4;

export interface FirstRunModel {
  stage: FirstRunStage;
  /** The disks chosen in the wizard; at most four jars are drawn. */
  disks: number;
  /** The first app's colour, or null before one is chosen. */
  app: ColourKey | null;
  /** The `frame.now` at which the stage changed; null draws the stage complete. */
  changedAt: number | null;
  /** The real yard for the last stage. */
  yard?: YardModel;
}

const W = 3.6;
const D = 2.6;
/** The plot, the road out and the lowered container, constant so the picture never rescales between stages. */
const BOUNDS: Bounds3 = { minX: 0, maxX: W + 0.2, minY: 0, maxY: D + 0.75, minZ: -0.2, maxZ: 1.9 };
const JARS: ReadonlyArray<readonly [number, number, number]> = [
  [0.5, 0.45, 0.6],
  [1.15, 0.45, 0.45],
  [0.5, 1.05, 0.7],
  [1.15, 1.05, 0.3],
];
const GATE = { x0: 1.9, x1: 3.1, van: { x: 3.15, y: D + 0.2 } } as const;
const clamp01 = (v: number) => Math.max(0, Math.min(1, v));

/** The jars that stand when `count` disks were chosen: one at least, four at most. */
export function jarCount(disks: number): number {
  return Math.max(1, Math.min(MAX_JARS, Math.round(disks)));
}

function drawPlot(c: CanvasRenderingContext2D, frame: ClayFrame, m: FirstRunModel, yp: YardPalette): boolean {
  const i = stageIndex(m.stage);
  const p = eventProgress(m.changedAt, frame.now, GROW_MS, frame.reduced);
  const g = easeInOut(p);
  const { ox, oy, s } = fitBox(BOUNDS, frame.w, frame.h);
  const K = new Clay(c, ox, oy, s, yp);
  ground(K, 0, 0, W, D, yp, { bays: i >= 5 ? [[0.4, 1.4, 1.3, 0.75]] : [] });
  // The box's dashed outline, waiting for the box.
  if (i === 0) {
    ghost(K, 2.2, 0.4, 0, 0.62, yp, 0.95, 1.05);
    return false;
  }
  fence(K, W, D, yp, { upTo: i === 1 ? g : 1 });
  server(sub(K, 2.2, 0.4, (i === 1 ? 1 - g : 0) * 1.5, 0.9), 0, 0, 0, yp, { state: 'ok' });

  if (i >= 2) {
    const jars = jarCount(m.disks);
    for (let n = 0; n < jars; n++) {
      const [x, y, level] = JARS[n] as readonly [number, number, number];
      const k = i === 2 ? clamp01(g * 1.6 - n * 0.2) : 1;
      if (k > 0.02) jar(sub(K, x, y, 0, k), 0, 0, 0, 0.26, 0.75, level, appColour('blue', yp), yp);
    }
  }
  if (i >= 3) {
    // The gate on the front edge, and a road out of it that lengthens.
    const reach = i === 3 ? g : 1;
    gatePosts(K, GATE.x0, GATE.x1, D, yp);
    const road = mix(yp.g[3], yp.g[4], 0.4);
    const x = (GATE.x0 + GATE.x1) / 2 + 0.04;
    K.poly([[x - 0.3, D, 0], [x + 0.3, D, 0], [x + 0.3, D + 0.7 * reach, 0], [x - 0.3, D + 0.7 * reach, 0]], road);
  }
  if (i >= 4) {
    const slide = i === 4 ? (1 - g) * 1.2 : 0;
    van(K, GATE.van.x + slide, GATE.van.y, 0, yp);
  }
  if (i >= 5) {
    const drop = i === 5 ? (1 - g) * 1.4 : 0;
    const spot = container(K, 0.5, 1.5, drop, 1.1, appColour(m.app ?? 'drift', yp), yp);
    lamp(K, ...spot, i === 5 && g < 1 ? 'busy' : 'ok', yp);
  }
  return p < 1 && !frame.reduced;
}

/** Draws the first-run picture; true only while the newest part grows in. */
export function drawFirstRun(c: CanvasRenderingContext2D, frame: ClayFrame, m: FirstRunModel, o: DrawYardOptions = {}): boolean {
  const yp = o.yp ?? yardPalette(frame.pal);
  if (m.stage === 'done' && m.yard) return drawYard(c, frame, m.yard, { ...o, yp });
  return drawPlot(c, frame, m, yp);
}
