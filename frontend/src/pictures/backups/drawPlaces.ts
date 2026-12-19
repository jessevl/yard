/**
 * @file drawPlaces.ts
 * @description The three places a copy lives: the box, a disk here and off-site, each with a light for how fresh its newest good copy is (the 3-2-1 rule, drawn). A place with nothing set up, or a disk that is not attached, is a dashed outline. Dashed lines join the places. Fitted to its box so the three keep their size at 375 px.
 * Used by: pictures/backups/PlacesCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { mix } from '@frameer/icons/palette';
import { fitBox } from '@frameer/clay/fit';
import { server } from '@/pictures/kit/machines';
import { yardPalette, type YardPalette } from '@/pictures/kit/palette';
import { ghost, lamp } from '@/pictures/kit/pieces';
import { sub } from '@frameer/clay/shapes';
import { cloud } from '@/pictures/kit/things';
import type { Place } from './model';

/** One bounding box for all three places, so they keep the same scale side by side. */
const BOUNDS = { minX: -0.45, maxX: 0.65, minY: -0.5, maxY: 0.4, minZ: 0, maxZ: 1.7 };

/** Draws the places in a row of thirds; still, so it returns false. */
export function drawPlaces(c: CanvasRenderingContext2D, frame: ClayFrame, places: readonly Place[]): boolean {
  const yp = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const n = Math.max(1, places.length);
  const slot = frame.w / n;
  const f = fitBox(BOUNDS, slot, frame.h, 8);
  places.forEach((p, i) => {
    const K = new Clay(c, slot * i + f.ox, f.oy, f.s, frame.pal);
    const l = p.lamp;
    if (p.key === 'box') {
      server(sub(K, -0.3, -0.45, 0, 0.85), 0, 0, 0, yp, { state: l ?? 'ok', power: l !== 'off', mode: 'all' });
    } else if (p.key === 'disk') {
      if (p.present) {
        K.shadow(0.2, 0.2, 0, 0.8, 0.14);
        K.box(-0.4, -0.25, 0, 1.0, 0.6, 0.26, yp.g[6]);
        if (l) lamp(K, 0.6, 0.2, 0.13, l, yp, { r: 0.22, mode: 'all' });
      } else {
        ghost(K, -0.4, -0.25, 0, 1.0, yp, 0.6, 0.26);
        if (l) lamp(K, 0.6, 0.2, 0.13, l, yp, { r: 0.22, mode: 'all' });
      }
    } else {
      if (p.lamp === null) {
        ghost(K, -0.4, -0.3, 0, 0.8, yp, 0.65, 0.45);
        cloud(K, 0, 0, 1.15, 0.95, yp, mix(yp.g[2], yp.g[3], 0.5));
      } else {
        K.box(-0.4, -0.3, 0, 0.8, 0.65, 0.45, yp.g[1]);
        cloud(K, 0, 0, 1.15, 0.95, yp);
        lamp(K, 0.42, 0.1, 0.3, p.lamp, yp, { r: 0.22, mode: 'all' });
      }
    }
  });
  // The dashed joins between the places, at the height of their middles.
  c.save();
  c.setLineDash([2, 5]);
  c.strokeStyle = yp.g[4];
  c.lineWidth = 1.3;
  c.beginPath();
  const y = f.oy - f.s * 0.3;
  for (let i = 0; i < n - 1; i++) {
    c.moveTo(slot * (i + 0.5) + slot * 0.2, y);
    c.lineTo(slot * (i + 1.5) - slot * 0.2, y);
  }
  c.stroke();
  c.restore();
  return false;
}
