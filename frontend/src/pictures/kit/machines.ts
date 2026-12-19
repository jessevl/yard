/**
 * @file machines.ts
 * @description The yard's machines: the box itself (the office, with its grille and power light), a tower crane and a box van. Still by design: no heat, no blinking disk light; a van's hazards are a steady glow whose strength the caller sets.
 * Used by: the yard, app, update, backup, settings, first-run and empty pictures.
 */
import type { Clay, Point3 } from '@frameer/clay/clay';
import { material } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import { lamp, type Lamp, type LampMode } from './pieces';
import { rgbOf, type YardPalette } from './palette';
import { circleYPath } from '@frameer/clay/shapes';

/** The box: a small tower with a grille on its face and a power light. `power: false` puts every light out. Returns the top centre. */
export function server(K: Clay, x: number, y: number, z: number, yp: YardPalette, o: { state?: Lamp; power?: boolean; mode?: LampMode } = {}): Point3 {
  const g = yp.g;
  const w = 0.62;
  const d = 0.95;
  const h = 1.05;
  K.shadow(x + w / 2, y + d / 2, z, 0.9, 0.16);
  K.box(x, y, z, w, d, h, g[1]);
  const f = x + w + 0.002;
  const grille = mix(g[1], g[5], 0.35);
  for (let i = 0; i < 6; i++) K.line([f, y + 0.18, z + 0.28 + i * 0.08], [f, y + d - 0.18, z + 0.28 + i * 0.08], grille, 1);
  K.poly([[f, y + 0.12, z + h - 0.2], [f, y + d - 0.12, z + h - 0.2], [f, y + d - 0.12, z + h - 0.1], [f, y + 0.12, z + h - 0.1]], mix(g[1], g[3], 0.6));
  lamp(K, f + 0.01, y + 0.2, z + h - 0.15, o.power === false ? 'off' : (o.state ?? 'ok'), yp, { r: 0.22, mode: o.mode });
  K.sphere(f + 0.01, y + 0.36, z + h - 0.15, 0.04, g[3]);
  return [x + w / 2, y + d / 2, z + h];
}

/** A tower crane: mast at (x, y), jib along -x to the hook at `hookX`; the cable comes down to `hookZ` (null: no cable, the hook at rest). */
export function tower(K: Clay, x: number, y: number, H: number, hookX: number, hookZ: number | null, yp: YardPalette): void {
  const g = yp.g;
  const col = material(g[5], K.pal);
  K.shadow(x + 0.07, y + 0.07, 0, 0.35, 0.14);
  K.box(x - 0.1, y - 0.1, 0, 0.34, 0.34, 0.08, g[4]);
  K.box(x, y, 0.08, 0.14, 0.14, H, col);
  for (let z = 0.3; z < H - 0.2; z += 0.3) K.line([x + 0.14, y, z], [x + 0.14, y + 0.14, z + 0.3], mix(g[5], g[6], 0.5), 0.8);
  K.box(hookX - 0.1, y + 0.02, H + 0.08, x - hookX + 0.24, 0.1, 0.08, col);
  K.box(x + 0.14, y + 0.02, H + 0.08, 0.45, 0.1, 0.08, g[6]);
  K.box(x + 0.42, y - 0.03, H - 0.12, 0.2, 0.2, 0.2, g[4]);
  K.box(x - 0.02, y, H - 0.05, 0.18, 0.14, 0.32, mix(g[1], g[2], 0.5));
  K.box(hookX - 0.06, y - 0.02, H, 0.18, 0.14, 0.08, g[6]);
  if (hookZ !== null) K.line([hookX + 0.03, y + 0.05, H], [hookX + 0.03, y + 0.05, hookZ], g[7], 1.1);
}

/** A small van with a box body. `hazard` (0..1) is the strength of the steady orange glow of its hazard lights. */
export function van(K: Clay, x: number, y: number, z: number, yp: YardPalette, o: { body?: string; hazard?: number } = {}): void {
  const g = yp.g;
  const L = 0.95;
  const d = 0.46;
  K.shadow(x + L / 2, y + d / 2, z, 0.6, 0.14);
  const body = o.body ?? g[0];
  K.box(x, y, z + 0.1, L * 0.68, d, 0.48, body);
  K.box(x + L * 0.68, y + 0.02, z + 0.1, L * 0.32, d - 0.04, 0.34, mix(body, g[2], 0.4));
  K.poly([[x + L, y + 0.06, z + 0.3], [x + L, y + d - 0.06, z + 0.3], [x + L, y + d - 0.06, z + 0.42], [x + L, y + 0.06, z + 0.42]], mix(g[5], yp.hue.blue.fill, 0.3));
  for (const u of [0.18, L - 0.2]) {
    circleYPath(K, x + u, y + d + 0.001, z + 0.1, 0.09, Math.PI / 20);
    K.c.fillStyle = g[7];
    K.c.fill();
  }
  const hazard = Math.max(0, Math.min(1, o.hazard ?? 0));
  if (hazard > 0) K.glow(x + L, y + 0.08, z + 0.22, 0.25 * K.s, rgbOf(yp.warn, K.pal.warm), 0.7 * hazard);
}
