/**
 * @file drawAppBay.ts
 * @description An app's own bay on a slab of yard, for the top of its page: the bay with its light (only what needs a look), a faded container at its side while Yard keeps the old version to roll back to, the gate posts at the right end and, when an update waits, the van outside the gate with one crate in the app's colour. When the app needs a look a small cloud hangs over it, with rain when it failed. A restarting app has its top container lifted by the crane for at most a minute, then held up, still. Fitted into its box so nothing is cut at 375 px.
 * Used by: pictures/bay/AppBayCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '@/pictures/kit/container';
import { fitBox } from '@frameer/clay/fit';
import { van } from '@/pictures/kit/machines';
import { LIFT_MAX_MS } from '@/pictures/kit/motion';
import { appColour, yardPalette } from '@/pictures/kit/palette';
import { bay, ground } from '@/pictures/kit/pieces';
import { weatherCloud } from '@/pictures/yard/layers/weather';
import type { AppBayModel } from './model';

/** The slab (4.0 by 1.6) and the bay on it. */
export const SLAB = { w: 4.0, d: 1.6 };
export const BAY_AT = { x: 0.6, y: 0.25 };
const GATE_X = 3.4;
const VAN_AT = { x: 3.55, y: 0.55 };
const HELD = 0.4;
/** The cloud hangs above the bay's top container, as in the yard. */
const CLOUD_AT = { x: BAY_AT.x + 0.55, y: BAY_AT.y + 0.5, z: 2.1 };

/** The kept version stands to the right of the bay, between it and the gate. */
const KEPT_AT = { x: 2.05, y: 0.5 };

/** How far the crane has lifted the top container: it eases with a slow swell for a minute, then holds. */
function lift(m: AppBayModel, frame: ClayFrame, seen: number | null): { z: number; moving: boolean } {
  if (!m.restarting) return { z: 0, moving: false };
  if (frame.reduced || seen === null) return { z: HELD, moving: false };
  const t = frame.now - seen;
  if (t >= LIFT_MAX_MS) return { z: HELD, moving: false };
  return { z: 0.25 + 0.3 * (0.5 - 0.5 * Math.cos(t / 900)), moving: true };
}

/** Draws the bay; returns true only while the crane is still lifting a restarting app's container or its rain still falls. `seen` is the `frame.now` the restart was first drawn, `rainSeen` the one of the rain. */
export function drawAppBay(c: CanvasRenderingContext2D, frame: ClayFrame, m: AppBayModel, seen: number | null = null, rainSeen: number | null = null): boolean {
  const yp = yardPalette(frame.pal);
  const maxX = m.update ? VAN_AT.x + 0.95 : SLAB.w;
  const f = fitBox({ minX: 0, maxX, minY: 0, maxY: SLAB.d, minZ: 0, maxZ: m.weather ? 2.5 : 1.5 }, frame.w, frame.h);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  ground(K, 0, 0, SLAB.w, SLAB.d, yp, {});
  const up = lift(m, frame, seen);
  bay(K, BAY_AT.x, BAY_AT.y, m.bay, yp, { mode: 'problems', liftTop: up.z });
  if (m.previous) container(K, KEPT_AT.x, KEPT_AT.y, 0, 1.1, mix(appColour(m.bay.colour, yp), yp.g[3], 0.55), yp, { decal: false });
  for (const y of [0.4, 1.2]) K.box(GATE_X, y, 0, 0.08, 0.08, 0.6, yp.g[5]);
  if (m.update) {
    van(K, VAN_AT.x, VAN_AT.y, 0, yp);
    container(K, VAN_AT.x + 0.03, VAN_AT.y + 0.04, 0.58, 0.28, appColour(m.bay.colour, yp), yp, { d: 0.36, h: 0.24, decal: false });
  }
  const raining = m.weather ? weatherCloud(K, yp, CLOUD_AT, m.weather, rainSeen, frame.now, frame.reduced) : false;
  return up.moving || raining;
}
