/**
 * @file layout.ts
 * @description Where things stand in the yard: the six bay slots, the slab, the gate, the office and the crane. One place, so the composition and the later layers (weather, trees, power, the backup van) agree on the same coordinates.
 * Used by: pictures/yard (drawYard and every layer).
 */
import type { Bounds3 } from '@frameer/clay/fit';

/** The x and y of each bay's corner: front row first, then behind it; the last slot stands beside the crane. */
export const SLOTS: ReadonlyArray<readonly [number, number]> = [
  [0.35, 1.85],
  [1.95, 1.85],
  [0.35, 0.3],
  [1.95, 0.3],
  [3.55, 1.85],
  [3.55, 0.3],
];
export const YW = 5.3;
export const YD = 3.25;

/** The gate is two posts on the front edge, with the van waiting outside. */
export const GATE = { x0: 1.55, x1: 2.75, y: YD, van: { x: 1.75, y: YD + 0.35 } } as const;

/** The office: the box, set down small by the gate. */
export const OFFICE = { x: 4.65, y: 2.15, k: 0.75 } as const;

/** The tower crane stands beside the back-right bay; its hook rests at (restX, restZ) and works over that bay at workX. */
export const CRANE = { x: 4.85, y: 0.93, height: 2.3, workX: 4.1, restX: 4.2, restZ: 1.6, slot: 5 } as const;

/** The three corners with a floodlight. */
export const LIGHTS: ReadonlyArray<readonly [number, number]> = [
  [0.2, 0.2],
  [YW - 0.2, 0.2],
  [0.2, YD - 0.2],
];

/** The yard plus the crane's height and the van outside the gate. Constant, so the picture never rescales when a crate arrives. */
export function yardBounds(): Bounds3 {
  return { minX: 0, maxX: YW + 0.4, minY: 0, maxY: YD + 0.9, minZ: -0.2, maxZ: 2.4 };
}
