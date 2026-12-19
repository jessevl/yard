/**
 * @file things.ts
 * @description The smaller things of the yard: a glass jar for a disk (fill, lid, crack, dashed when not attached), a cloud for off-site copies, a cottage for the house a way in leads to, and a mailbox for a person.
 * Used by: the disk, backup, network, people, first-run, settings and sign-in pictures.
 */
import type { Clay } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import { ghost } from './pieces';
import type { YardPalette } from './palette';
import { roof } from '@frameer/clay/shapes';

/** A glass jar for a disk: the contents to `level` (0..1) in `colour`, a lid (dark when sleeping), and the glass over it. */
export function jar(
  K: Clay,
  x: number,
  y: number,
  z: number,
  r: number,
  h: number,
  level: number,
  colour: string,
  yp: YardPalette,
  o: { offline?: boolean; crack?: boolean; sleeping?: boolean; lid?: boolean } = {},
): void {
  const g = yp.g;
  const c = K.c;
  const dark = K.pal.dark;
  K.shadow(x, y, z, r * 1.5, 0.14);
  if (o.offline) {
    c.save();
    c.setLineDash([4, 4]);
    K.ring(x, y, z, r, g[4], 1.3, 1);
    const [cx, cy, rx] = K.ell(x, y, z, r);
    c.strokeStyle = g[4];
    c.lineWidth = 1.3;
    c.beginPath();
    c.moveTo(cx - rx, cy);
    c.lineTo(cx - rx, cy - h * K.s);
    c.moveTo(cx + rx, cy);
    c.lineTo(cx + rx, cy - h * K.s);
    c.stroke();
    c.restore();
    K.ring(x, y, z + h, r, g[4], 1.3, 0.8);
    return;
  }
  // Back of the glass.
  c.globalAlpha = dark ? 0.35 : 0.55;
  K.cyl(x, y, z, r, h, mix(g[0], yp.hue.blue.fill, 0.35), { topFill: 'rgba(0,0,0,0)' });
  c.globalAlpha = 1;
  if (level > 0.01) K.cyl(x, y, z + 0.02, r * 0.9, Math.max(0.02, (h - 0.06) * level), colour);
  // The glass in front: rim, edges and a streak of light.
  const [cx, cy, rx, ry] = K.ell(x, y, z, r);
  const top = cy - h * K.s;
  c.save();
  c.strokeStyle = g[5];
  c.globalAlpha = dark ? 0.5 : 0.55;
  c.lineWidth = 1.2;
  c.beginPath();
  c.moveTo(cx - rx, top);
  c.lineTo(cx - rx, cy);
  c.ellipse(cx, cy, rx, ry, 0, Math.PI, 0, true);
  c.lineTo(cx + rx, top);
  c.stroke();
  c.beginPath();
  c.ellipse(cx, top, rx, ry, 0, 0, Math.PI * 2);
  c.stroke();
  c.globalAlpha = dark ? 0.18 : 0.55;
  c.fillStyle = mix(g[0], '#FFFFFF', 0.6);
  c.fillRect(cx - rx * 0.62, top + ry, rx * 0.16, h * K.s - ry * 1.5);
  c.restore();
  if (o.lid !== false) K.cyl(x, y, z + h, r * 1.04, 0.1, o.sleeping ? g[5] : g[4]);
  if (o.crack) {
    c.save();
    c.strokeStyle = yp.warn;
    c.lineWidth = 1.3;
    c.beginPath();
    const [a, b] = K.p(x + r * 0.35, y + r * 0.85, z + h * 0.85);
    c.moveTo(a, b);
    c.lineTo(a + 4, b + 7);
    c.lineTo(a + 1, b + 11);
    c.lineTo(a + 5, b + 18);
    c.stroke();
    c.restore();
  }
}

/** A soft clay cloud, for off-site copies and for weather. */
export function cloud(K: Clay, x: number, y: number, z: number, k: number, yp: YardPalette, tone?: string): void {
  const base = tone ?? (K.pal.dark ? yp.g[3] : yp.g[0]);
  K.sphere(x - 0.3 * k, y + 0.1 * k, z, 0.26 * k, base);
  K.sphere(x + 0.28 * k, y - 0.05 * k, z, 0.24 * k, base);
  K.sphere(x, y, z + 0.14 * k, 0.34 * k, base);
}

/** A small house body with a gabled roof and windows; `lit` lights the windows. */
export function cottage(K: Clay, x: number, y: number, w: number, d: number, h: number, roofColour: string, lit: boolean, yp: YardPalette): void {
  const g = yp.g;
  const wall = K.pal.dark ? g[4] : g[0];
  K.shadow(x + w / 2, y + d / 2, 0, 0.8, 0.14);
  K.box(x, y, 0, w, d, h, wall);
  roof(K, x, y, h, w, d, 0.32, roofColour, wall);
  const win = lit ? mix(yp.lit, g[0], 0.35) : g[5];
  K.poly([[x + 0.12, y + d + 0.003, h * 0.35], [x + 0.28, y + d + 0.003, h * 0.35], [x + 0.28, y + d + 0.003, h * 0.72], [x + 0.12, y + d + 0.003, h * 0.72]], win);
  K.poly([[x + w + 0.003, y + d * 0.3, h * 0.35], [x + w + 0.003, y + d * 0.6, h * 0.35], [x + w + 0.003, y + d * 0.6, h * 0.72], [x + w + 0.003, y + d * 0.3, h * 0.72]], win);
  if (lit) K.glow(x + w, y + d * 0.45, h * 0.55, 0.6 * K.s, K.pal.warm, 0.35);
}

/**
 * A mailbox on a post; its flag up in `colour` when `flag` (their folder has something new), the admin's with a brass knob.
 * `ghost` draws only the dashed outline of one that is not there yet.
 */
export function mailbox(K: Clay, x: number, y: number, yp: YardPalette, o: { flag: boolean; colour: string; admin?: boolean; ghost?: boolean }): void {
  const g = yp.g;
  if (o.ghost) {
    ghost(K, x - 0.2, y - 0.14, 0.7, 0.55, yp, 0.32, 0.32);
    const c = K.c;
    c.save();
    c.setLineDash([3, 4]);
    K.line([x + 0.05, y, 0], [x + 0.05, y, 0.7], g[4], 1.2);
    c.restore();
    return;
  }
  K.shadow(x, y, 0, 0.45, 0.14);
  K.box(x, y - 0.04, 0, 0.08, 0.08, 0.7, g[5]);
  K.box(x - 0.22, y - 0.16, 0.7, 0.6, 0.36, 0.3, g[1]);
  K.poly([[x + 0.38, y - 0.16, 0.7], [x + 0.38, y + 0.2, 0.7], [x + 0.38, y + 0.2, 1.0], [x + 0.38, y - 0.16, 1.0]], mix(g[1], g[3], 0.4));
  const up = o.flag ? 1 : 0;
  K.line([x - 0.05, y + 0.2, 0.8], [x - 0.05 + (1 - up) * 0.3, y + 0.2, 0.8 + up * 0.35], g[6], 2);
  K.poly(
    up
      ? [[x - 0.05, y + 0.2, 1.15], [x + 0.2, y + 0.2, 1.15], [x + 0.2, y + 0.2, 1.03], [x - 0.05, y + 0.2, 1.03]]
      : [[x + 0.15, y + 0.2, 0.82], [x + 0.25, y + 0.2, 0.82], [x + 0.25, y + 0.2, 0.74], [x + 0.15, y + 0.2, 0.74]],
    o.colour,
  );
  if (o.admin) K.sphere(x + 0.39, y + 0.02, 0.85, 0.045, mix(g[5], yp.hue.yellow.stroke, 0.6));
}
