/**
 * @file drawAddOn.ts
 * @description The six add-ons that float around the sign-in mark: a clay container in blue, teal, purple or orange, a glass jar 60% full in blue, and a mailbox with its flag up in green. Each is one still object fitted to its box; the floating is CSS, so nothing here ever returns true.
 * Used by: SignInAddOnCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import type { HueName } from '@frameer/lib/hues';
import { container } from '../kit/container';
import { yardPalette } from '../kit/palette';
import { jar, mailbox } from '../kit/things';

export type AddOnKind = 'container-blue' | 'container-teal' | 'container-purple' | 'container-orange' | 'jar' | 'mailbox';

const CONTAINER_BOUNDS: Bounds3 = { minX: 0, maxX: 1.3, minY: 0, maxY: 0.46, minZ: 0, maxZ: 0.5 };
const JAR_BOUNDS: Bounds3 = { minX: -0.4, maxX: 0.4, minY: -0.4, maxY: 0.4, minZ: 0, maxZ: 1 };
const MAILBOX_BOUNDS: Bounds3 = { minX: -0.25, maxX: 0.4, minY: -0.2, maxY: 0.25, minZ: 0, maxZ: 1.2 };

const CONTAINER_HUES: Partial<Record<AddOnKind, HueName>> = {
  'container-blue': 'blue',
  'container-teal': 'teal',
  'container-purple': 'purple',
  'container-orange': 'orange',
};

/** Draws one add-on; it is a still picture, so it never asks for another frame. */
export function drawAddOn(ctx: CanvasRenderingContext2D, frame: ClayFrame, kind: AddOnKind): boolean {
  ctx.clearRect(0, 0, frame.w, frame.h);
  const yp = yardPalette(frame.pal);
  const hue = CONTAINER_HUES[kind];
  if (hue) {
    const f = fitBox(CONTAINER_BOUNDS, frame.w, frame.h, 6);
    container(new Clay(ctx, f.ox, f.oy, f.s, frame.pal), 0, 0, 0, 1.3, yp.hue[hue].mid, yp, { d: 0.46, h: 0.5 });
  } else if (kind === 'jar') {
    const f = fitBox(JAR_BOUNDS, frame.w, frame.h, 6);
    jar(new Clay(ctx, f.ox, f.oy, f.s, frame.pal), 0, 0, 0, 0.4, 1, 0.6, yp.hue.blue.mid, yp);
  } else {
    const f = fitBox(MAILBOX_BOUNDS, frame.w, frame.h, 6);
    mailbox(new Clay(ctx, f.ox, f.oy, f.s, frame.pal), 0, 0, yp, { flag: true, colour: yp.hue.green.stroke });
  }
  return false;
}
