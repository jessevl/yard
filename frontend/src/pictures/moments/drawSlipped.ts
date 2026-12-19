/**
 * @file drawSlipped.ts
 * @description "Something went wrong": a container set down crooked beside its dashed bay, in orange. Still: it is a state of the page, not an event.
 * Used by: pictures/moments/SimpleCanvases.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '../kit/container';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { appColour, yardPalette, type YardPalette } from '../kit/palette';

// Wider than the drawing so the tilted container stays inside the box.
const BOUNDS: Bounds3 = { minX: -1.0, maxX: 1.2, minY: -0.5, maxY: 0.45, minZ: 0, maxZ: 0.6 };

export function drawSlipped(c: CanvasRenderingContext2D, frame: ClayFrame): boolean {
  const yp: YardPalette = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const { ox, oy, s } = fitBox(BOUNDS, frame.w, frame.h, 8);
  const K = new Clay(c, ox, oy, s, yp);
  const [x, y] = K.p(0, 0, 0);
  K.shadow(0, 0, 0, 1.2, 0.14);
  c.save();
  c.setLineDash([4, 4]);
  K.path([[-0.9, -0.35, 0], [0.1, -0.35, 0], [0.1, 0.25, 0], [-0.9, 0.25, 0]]);
  c.strokeStyle = yp.g[4];
  c.lineWidth = 1.2;
  c.stroke();
  c.restore();
  // The container sits at an angle: a second Clay at the rotated origin, the same scale.
  c.save();
  c.translate(x + 0.25 * s, y + 0.05 * s);
  c.rotate(0.16);
  container(new Clay(c, 0, 0, s, yp), -0.2, -0.1, 0, 0.95, appColour('orange', yp), yp);
  c.restore();
  return false;
}
