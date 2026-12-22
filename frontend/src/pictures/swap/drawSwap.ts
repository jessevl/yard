/**
 * @file drawSwap.ts
 * @description An update as a swap: the new version waits as a crate on the van at the gate; when the app restarts the crane lifts the old container off its stack, sets it aside, and lowers the new one on, over 2.4 s; done lights it green and keeps the old one faded at the side. A rollback plays the same swap backwards. After the swap, or with reduced motion, it is still.
 * Used by: pictures/swap/SwapCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { container } from '@/pictures/kit/container';
import { fitBox } from '@frameer/clay/fit';
import { van, tower } from '@/pictures/kit/machines';
import { easeInOut } from '@/pictures/kit/motion';
import { appColour, yardPalette, type ColourKey, type YardPalette } from '@/pictures/kit/palette';
import { ground, lamp, type Lamp } from '@/pictures/kit/pieces';
import type { SwapStage } from './model';

export interface SwapDrawModel {
  stage: SwapStage;
  colour: ColourKey;
  /** The `frame.now` at which this stage was first drawn; null draws the stage's end state. */
  seenStage: number | null;
}

export const SWAP_MS = 2400;
const SLAB = { w: 3.8, d: 2.3 };
const BOX = { x: 0.5, y: 0.45, L: 1.4, d: 0.7, h: 0.55 };
const ASIDE = { x: 2.3, y: 1.35 };
const VAN = { x: 0.6, y: 1.45 };
const MAST = { x: 4.15, y: 0.75, H: 2.2 };
const clamp01 = (v: number) => Math.min(1, Math.max(0, v));

/** Where the swap is (0 = the new crate waits, 1 = the new container is on the stack) and whether it is playing. */
function progress(m: SwapDrawModel, frame: ClayFrame): { p: number; moving: boolean } {
  const end = m.stage === 'swapping' || m.stage === 'done' ? 1 : 0;
  if (m.stage !== 'swapping' && m.stage !== 'back') return { p: end, moving: false };
  if (frame.reduced || m.seenStage === null) return { p: end, moving: false };
  const run = clamp01((frame.now - m.seenStage) / SWAP_MS);
  return { p: m.stage === 'back' ? 1 - run : run, moving: run < 1 };
}

function lampOf(m: SwapDrawModel, p: number): Lamp | null {
  if (m.stage === 'done' || m.stage === 'restored') return p >= 0.99 || m.stage === 'restored' ? 'ok' : 'busy';
  return p >= 0.65 ? 'busy' : null;
}

function crate(K: Clay, yp: YardPalette, colour: string, x: number, y: number, z: number) {
  container(K, x, y, z, 0.28, colour, yp, { d: 0.36, h: 0.24, decal: false });
}

/** Draws the swap at its progress; returns true only while the crane is moving. */
export function drawSwap(c: CanvasRenderingContext2D, frame: ClayFrame, m: SwapDrawModel): boolean {
  const yp = yardPalette(frame.pal);
  const f = fitBox({ minX: 0, maxX: MAST.x + 0.5, minY: 0, maxY: SLAB.d, minZ: 0, maxZ: MAST.H + 0.35 }, frame.w, frame.h);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  const colour = appColour(m.colour, yp);
  const old = mix(colour, yp.g[3], 0.55);
  const { p, moving } = progress(m, frame);
  const up = easeInOut(clamp01(p / 0.35));
  const across = easeInOut(clamp01((p - 0.35) / 0.3));
  const down = easeInOut(clamp01((p - 0.65) / 0.3));
  ground(K, 0, 0, SLAB.w, SLAB.d, yp, { bays: [[BOX.x, BOX.y, BOX.L, BOX.d]] });
  container(K, BOX.x, BOX.y, 0, BOX.L, colour, yp, { d: BOX.d, h: BOX.h });
  // The new version waits on the van until the crane takes it.
  van(K, VAN.x, VAN.y, 0, yp);
  if (p < 0.65) crate(K, yp, colour, VAN.x + 0.03, VAN.y + 0.04, 0.58);
  let hookX = BOX.x + 0.67;
  let hookZ: number | null = null;
  if (p < 0.65) {
    const x = BOX.x + across * (ASIDE.x - BOX.x);
    const z = BOX.h + up * 1;
    const at = container(K, x, BOX.y, z, BOX.L, p === 0 ? colour : old, yp, { d: BOX.d, h: BOX.h });
    if (p === 0 && m.stage === 'restored') lamp(K, at[0], at[1], at[2], 'ok', yp, { mode: 'all' });
    if (m.stage === 'failed') lamp(K, at[0], at[1], at[2], 'bad', yp, { mode: 'all' });
    if (p > 0) {
      hookX = x + 0.67;
      hookZ = z + BOX.h;
    }
  } else {
    container(K, ASIDE.x, ASIDE.y, 0, BOX.L, old, yp, { d: BOX.d, h: BOX.h });
    const z = BOX.h + (1 - down) * 1;
    const at = container(K, BOX.x, BOX.y, z, BOX.L, colour, yp, { d: BOX.d, h: BOX.h });
    if (down < 0.99) hookZ = z + BOX.h;
    const kind = lampOf(m, p);
    if (kind) lamp(K, at[0], at[1], at[2], kind, yp, { mode: 'all' });
  }
  tower(K, MAST.x, MAST.y, MAST.H, hookX, hookZ, yp);
  return moving;
}
