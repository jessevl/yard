/**
 * @file drawBuild.ts
 * @description An app built in place: a marked plot where the floor of the container is laid plank by plank while images are pulled, the walls rise from the ground while it is created and started, its light is warm white while Yard waits for health, green when it is done, red where a failure stopped it. A stage that has not ended yet moves; once it has, or with reduced motion, the picture is still.
 * Used by: pictures/build/BuildCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { container } from '@/pictures/kit/container';
import { fitBox } from '@frameer/clay/fit';
import { easeInOut } from '@/pictures/kit/motion';
import { appColour, yardPalette, type ColourKey } from '@/pictures/kit/palette';
import { ghost, ground, lamp, type Lamp } from '@/pictures/kit/pieces';
import type { BuildStage } from './model';

export interface BuildDrawModel {
  stage: BuildStage;
  colour: ColourKey;
  /** The `frame.now` at which this stage was first drawn; null draws the stage's end state. */
  seenStage: number | null;
  /** For a failure: the stage the deploy had reached (the walls stay where they stopped). */
  reached?: Exclude<BuildStage, 'done' | 'failed'>;
}

export const PLOT = { w: 3.6, d: 2.2 };
const BOX = { x: 0.5, y: 0.45, L: 1.4, d: 0.7, h: 0.55 };
/** One plank every 1.2 s, 9 of 10 until the pull ends. */
export const PLANK_MS = 1200;
export const RISE_MS = 1200;
const PLANKS = 10;

/** Planks laid, and whether the pull is still laying them. */
function planks(m: BuildDrawModel, frame: ClayFrame): { n: number; moving: boolean } {
  if (m.stage === 'failed') return { n: 6, moving: false };
  if (m.stage !== 'pull') return { n: PLANKS, moving: false };
  if (frame.reduced || m.seenStage === null) return { n: PLANKS - 1, moving: false };
  const n = Math.floor(Math.max(0, frame.now - m.seenStage) / PLANK_MS);
  return n >= PLANKS - 1 ? { n: PLANKS - 1, moving: false } : { n, moving: true };
}

/** How much of the container's height stands (0..1), and whether the walls are still rising. */
function walls(m: BuildDrawModel, frame: ClayFrame): { reveal: number; moving: boolean } {
  const stage = m.stage === 'failed' ? (m.reached ?? 'create') : m.stage;
  if (stage === 'pull') return { reveal: 0, moving: false };
  if (m.stage === 'failed') return { reveal: stage === 'create' ? 0.55 : 1, moving: false };
  if (stage !== 'create' || frame.reduced || m.seenStage === null) return { reveal: 1, moving: false };
  const p = Math.min(1, Math.max(0, (frame.now - m.seenStage) / RISE_MS));
  return { reveal: easeInOut(p), moving: p < 1 };
}

function lampOf(m: BuildDrawModel, reveal: number): Lamp | null {
  if (m.stage === 'done') return 'ok';
  if (m.stage === 'failed') return 'bad';
  return reveal >= 1 ? 'busy' : null;
}

/** Draws the build; returns true only while planks are still being laid or the walls are still rising. */
export function drawBuild(c: CanvasRenderingContext2D, frame: ClayFrame, m: BuildDrawModel): boolean {
  const yp = yardPalette(frame.pal);
  const f = fitBox({ minX: 0, maxX: PLOT.w, minY: 0, maxY: PLOT.d, minZ: 0, maxZ: 1.5 }, frame.w, frame.h);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  ground(K, 0, 0, PLOT.w, PLOT.d, yp, { bays: [[BOX.x, BOX.y, BOX.L, BOX.d]] });
  ghost(K, BOX.x, BOX.y, 0, BOX.L, yp, BOX.d, BOX.h);
  const colour = appColour(m.colour, yp);
  const floor = planks(m, frame);
  const wall = walls(m, frame);
  const plank = mix(colour, yp.g[0], 0.35);
  if (wall.reveal === 0) {
    for (let i = 0; i < floor.n; i++) K.box(BOX.x + i * 0.14, BOX.y, 0, 0.12, BOX.d, 0.04, plank, { flat: true });
  } else {
    // The walls come up from the ground: only the part below the rising line shows.
    const full = wall.reveal >= 1;
    if (!full) {
      const [, yb] = K.p(BOX.x + BOX.L, BOX.y + BOX.d, 0);
      const top = yb - (BOX.h + BOX.d) * K.s * wall.reveal - 10;
      c.save();
      c.beginPath();
      c.rect(0, top, frame.w, frame.h - top);
      c.clip();
    }
    const at = container(K, BOX.x, BOX.y, 0, BOX.L, colour, yp, { d: BOX.d, h: BOX.h });
    if (!full) c.restore();
    const kind = lampOf(m, wall.reveal);
    if (kind) lamp(K, at[0], at[1], full ? at[2] : at[2] * wall.reveal, kind, yp, { mode: 'all' });
    return floor.moving || wall.moving;
  }
  const kind = m.stage === 'failed' ? 'bad' : null;
  if (kind) lamp(K, BOX.x + BOX.L - 0.1, BOX.y + BOX.d - 0.1, 0.1, kind, yp, { mode: 'all' });
  return floor.moving;
}
