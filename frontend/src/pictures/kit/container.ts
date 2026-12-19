/**
 * @file container.ts
 * @description The shipping container: corrugated long side, doors on the end, the app's mark as a small decal. It lives in its own module (pieces.ts re-exports it) so a test can spy on it and count the containers a bay or a yard draws.
 * Used by: pieces.ts (`bay`), the yard, app, update, build and sign-in pictures.
 */
import type { Clay, Point3 } from '@frameer/clay/clay';
import { material } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import type { YardPalette } from './palette';

/** A container along x from (x, y, z), L long. Returns the spot for its lamp (top, at the door end). */
export function container(
  K: Clay,
  x: number,
  y: number,
  z: number,
  L: number,
  colour: string,
  yp: YardPalette,
  o: { d?: number; h?: number; off?: boolean; decal?: boolean } = {},
): Point3 {
  const d = o.d ?? 0.46;
  const h = o.h ?? 0.46;
  const base = o.off ? mix(colour, yp.g[3], 0.65) : colour;
  const m = material(base, K.pal);
  K.box(x, y, z, L, d, h, m);
  const rib = mix(m.l, '#000000', K.pal.dark ? 0.18 : 0.09);
  for (let u = 0.09; u < L - 0.05; u += 0.09) K.line([x + u, y + d, z + 0.04], [x + u, y + d, z + h - 0.04], rib, 0.8);
  const door = mix(m.r, '#000000', 0.12);
  K.line([x + L, y + d * 0.5, z + 0.03], [x + L, y + d * 0.5, z + h - 0.03], door, 1);
  K.line([x + L, y + d * 0.3, z + 0.03], [x + L, y + d * 0.3, z + h - 0.03], door, 0.7);
  K.line([x + L, y + d * 0.7, z + 0.03], [x + L, y + d * 0.7, z + h - 0.03], door, 0.7);
  if (o.decal !== false) {
    const yy = y + d + 0.002;
    K.poly([[x + 0.12, yy, z + h * 0.32], [x + 0.3, yy, z + h * 0.32], [x + 0.3, yy, z + h * 0.7], [x + 0.12, yy, z + h * 0.7]], mix(m.l, '#FFFFFF', 0.55));
  }
  return [x + L - 0.1, y + d - 0.1, z + h + 0.06];
}
