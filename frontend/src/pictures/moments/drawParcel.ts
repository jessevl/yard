/**
 * @file drawParcel.ts
 * @description The parcel on the step: a box on a pallet, tied with string and a bow in the orange stroke (coral is for actions, not for pictures). It bobs for the first six seconds after it arrives, then rests; "Open" cuts the string and the flaps fall open over half a second. With reduced motion it is drawn in its final state, still.
 * Used by: pictures/moments/ParcelCanvas.tsx.
 */
import { Clay, easeOut } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { REST_MS, eventProgress } from '../kit/motion';
import { yardPalette, type YardPalette } from '../kit/palette';

export const OPEN_MS = 500;
const BOUNDS: Bounds3 = { minX: -0.9, maxX: 0.9, minY: -0.5, maxY: 0.5, minZ: 0, maxZ: 1.15 };

export interface ParcelModel {
  /** The parcel has been opened (the string is off and the flaps are out). */
  opened: boolean;
  /** The `frame.now` at which the parcel, or its being opened, was first drawn. */
  since: number;
}

/** True while the bob or the flaps still move. */
export function parcelMoving(m: ParcelModel, now: number, reduced: boolean): boolean {
  if (reduced) return false;
  return now - m.since < (m.opened ? OPEN_MS : REST_MS);
}

export function drawParcel(c: CanvasRenderingContext2D, frame: ClayFrame, m: ParcelModel): boolean {
  const yp: YardPalette = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const g = yp.g;
  const { ox, oy, s } = fitBox(BOUNDS, frame.w, frame.h, 8);
  const K = new Clay(c, ox, oy, s, yp);
  const string = yp.hue.orange.stroke;
  const bobbing = !m.opened && parcelMoving(m, frame.now, frame.reduced);
  const bob = bobbing ? Math.max(0, Math.sin((frame.now - m.since) / 1400)) * 0.04 : 0;
  K.shadow(0, 0, 0, 1.0, 0.18);
  K.box(-0.7, -0.5, 0, 1.4, 1.0, 0.16, g[4]);
  K.box(-0.5, -0.38, 0.16 + bob, 1.0, 0.76, 0.62, g[2]);
  const top = 0.78 + bob;
  if (!m.opened) {
    K.line([0, -0.38, top], [0, 0.38, top], string, 1.6).line([-0.5, 0, top], [0.5, 0, top], string, 1.6);
    K.line([0, 0.38, top], [0, 0.38, 0.16 + bob], string, 1.6).line([0.5, 0, top], [0.5, 0, 0.16 + bob], string, 1.6);
    const [bx, by] = K.p(0, 0, top + 0.02);
    const r = 0.11 * K.s;
    c.fillStyle = string;
    c.beginPath();
    c.ellipse(bx - r, by - r * 0.3, r, r * 0.55, -0.4, 0, Math.PI * 2);
    c.ellipse(bx + r, by - r * 0.3, r, r * 0.55, 0.4, 0, Math.PI * 2);
    c.fill();
  } else {
    // The opening shows the dark inside, then the flaps fall outward from the two long edges.
    K.poly([[-0.46, -0.34, top], [0.46, -0.34, top], [0.46, 0.34, top], [-0.46, 0.34, top]], g[5]);
    const f = easeOut(eventProgress(m.since, frame.now, OPEN_MS, frame.reduced));
    const out = 0.05 + 0.3 * f;
    const up = 0.14 * (1 - f) + 0.02;
    K.poly([[-0.5, -0.38, top], [0.5, -0.38, top], [0.5, -0.38 - out, top + up], [-0.5, -0.38 - out, top + up]], g[1], g[3]);
    K.poly([[-0.5, 0.38, top], [0.5, 0.38, top], [0.5, 0.38 + out, top + up], [-0.5, 0.38 + out, top + up]], g[0], g[3]);
  }
  K.box(0.12, -0.38, 0.5 + bob, 0.3, 0.02, 0.2, g[0]);
  return parcelMoving(m, frame.now, frame.reduced);
}
