/**
 * @file pieces.ts
 * @description The tailnet and public ways as small dioramas. The tailnet: a grassy hill, a stone portal and a road coming out of it, with a light at the far end of the tunnel while it is open. The public way: a road and a striped boom gate (raised while open, down while closed) on a post that carries the certificate light. Both take a `tone`, so a way that is off greys as a whole.
 * Used by: pictures/network/drawWays.ts.
 */
import type { Clay, Point3 } from '@frameer/clay/clay';
import { material } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import { lamp, type Lamp } from '@/pictures/kit/pieces';
import { rgbOf, type YardPalette } from '@/pictures/kit/palette';
import { grassOf, road, tile, type Tone } from './scenery';

/** Half-sizes of the tunnel's and the gate's tiles. */
export const WAY_TILE = { hw: 0.78, hd: 0.68 };

const HILL = { x: -0.22, y: 0, r: 0.6 };

/** A dome of grass standing on the ground: a sphere's upper half, its lower edge the circle it stands on. */
function hill(K: Clay, colour: string): void {
  const [cx, cy, rx, ry] = K.ell(HILL.x, HILL.y, 0, HILL.r);
  const c = K.c;
  K.shadow(HILL.x + 0.1, HILL.y + 0.1, 0, HILL.r * 0.7, 0.12);
  c.save();
  c.beginPath();
  c.rect(cx - rx - 2, cy - rx * 2, rx * 2 + 4, rx * 2);
  c.ellipse(cx, cy, rx, ry, 0, 0, Math.PI);
  c.clip();
  K.sphere(HILL.x, HILL.y, 0, (rx / K.s) * 1.0, colour);
  c.restore();
}

/** The arch of the portal in the plane x = px around y = yc: jambs up to `spring`, then a half circle of radius r. */
function archPath(K: Clay, px: number, yc: number, spring: number, r: number): void {
  const pts: Point3[] = [[px, yc + r, 0], [px, yc + r, spring]];
  for (let i = 0; i <= 16; i++) {
    const a = (i * Math.PI) / 16;
    pts.push([px, yc + Math.cos(a) * r, spring + Math.sin(a) * r]);
  }
  pts.push([px, yc - r, 0]);
  K.path(pts);
}

/** The tailnet way: the hill, its portal and the road out. `open` lights the far end of the tunnel. */
export function tunnelScene(K: Clay, yp: YardPalette, tone: Tone, open: boolean): void {
  const g = yp.g;
  const dark = yp.dark;
  tile(K, 0, 0, WAY_TILE.hw, WAY_TILE.hd, yp, tone);
  hill(K, tone(mix(grassOf(yp), yp.hue.green.mid, 0.3)));

  // The headwall: a stone face with a coping, a lighter arch ring and the dark mouth.
  const px = 0.24;
  const yc = 0;
  const stone = tone(dark ? g[3] : mix(g[1], g[2], 0.6));
  K.box(px - 0.1, yc - 0.3, 0, 0.1, 0.6, 0.44, stone);
  K.box(px - 0.12, yc - 0.32, 0.44, 0.14, 0.64, 0.05, tone(dark ? g[4] : g[2]));
  const f = px + 0.003;
  const ring = tone(dark ? mix(g[3], g[2], 0.5) : g[0]);
  archPath(K, f, yc, 0.18, 0.21);
  K.c.fillStyle = ring;
  K.c.fill();
  archPath(K, f + 0.001, yc, 0.18, 0.165);
  const c = K.c;
  const [, top] = K.p(f, yc, 0.345);
  const [, bottom] = K.p(f, yc, 0);
  const mouth = c.createLinearGradient(0, top, 0, bottom);
  mouth.addColorStop(0, g[7]);
  mouth.addColorStop(1, mix(g[7], g[5], 0.35));
  c.fillStyle = mouth;
  c.fill();
  if (open) {
    c.save();
    c.clip();
    const light = rgbOf(yp.hue.blue.stroke, K.pal.warm);
    K.glow(f, yc - 0.03, 0.1, 0.16 * K.s, light, 0.55);
    K.glow(f, yc - 0.03, 0.1, 0.05 * K.s, '255,255,255', 0.8);
    c.restore();
  }

  road(K, px + 0.003, yc, WAY_TILE.hw - 0.02, yc, 0.165, yp, tone);
}

/**
 * A beam from P in the plane x = P[0], along +y (`dir` 1) or -y (-1), raised by `a`, length L: its +x face and top in `n`
 * stripes, and its end when that faces the viewer.
 */
function beam(K: Clay, P: Point3, dir: 1 | -1, a: number, L: number, stripes: readonly [string, string], n = 6): void {
  const t = 0.03;
  const u = [0, dir * Math.cos(a), Math.sin(a)] as const;
  const nv = [0, -dir * Math.sin(a), Math.cos(a)] as const;
  const at = (s: number, dn: number, dx: number): Point3 => [P[0] + dx, P[1] + u[1] * s + nv[1] * dn, P[2] + u[2] * s + nv[2] * dn];
  for (let i = 0; i < n; i++) {
    const s0 = (i * L) / n;
    const s1 = ((i + 1) * L) / n;
    const m = material(stripes[i % 2] ?? stripes[0], K.pal);
    K.poly([at(s0, -t, t), at(s1, -t, t), at(s1, t, t), at(s0, t, t)], m.r);
    K.poly([at(s0, t, -t), at(s1, t, -t), at(s1, t, t), at(s0, t, t)], m.t);
  }
  if (dir === 1) K.poly([at(L, -t, -t), at(L, -t, t), at(L, t, t), at(L, t, -t)], material(stripes[(n - 1) % 2] ?? stripes[0], K.pal).l);
}

/** How far the gate's arm is raised, in radians, while the way is open. */
const ARM_UP = Math.PI * 0.3;

/**
 * The public way: the road through and the boom gate with the certificate light on its post (`cert`, or none).
 * `open` raises the arm. Returns where the light is, for the renewal flash.
 */
export function gateScene(K: Clay, yp: YardPalette, tone: Tone, open: boolean, cert: Lamp | null): Point3 {
  const g = yp.g;
  const dark = yp.dark;
  tile(K, 0, 0, WAY_TILE.hw, WAY_TILE.hd, yp, tone);
  road(K, -WAY_TILE.hw + 0.02, 0, WAY_TILE.hw - 0.02, 0, 0.2, yp, tone);
  const paint = tone(dark ? g[5] : g[0]);

  // The gate stands on the near verge: its arm reaches back across the road and lifts up and away, clear of the light on the post.
  const px = 0.02;
  const py = 0.33;
  const pz = 0.34;
  const ax = px + 0.1;
  const steel = tone(dark ? g[3] : g[1]);
  const red = tone(mix(yp.hue.red.stroke, yp.hue.red.mid, 0.3));
  beam(K, [ax, py, pz], -1, open ? ARM_UP : 0, 0.78, [paint, red]);
  K.shadow(px, py, 0, 0.18, 0.16);
  K.box(px - 0.07, py - 0.07, 0, 0.14, 0.14, pz + 0.06, steel);
  K.box(px - 0.085, py - 0.085, pz + 0.06, 0.17, 0.17, 0.03, tone(dark ? g[4] : g[2]));
  K.cyl(px, py, pz + 0.09, 0.035, 0.05, tone(g[5]));
  K.cyl(ax + 0.03, py, pz - 0.035, 0.035, 0.07, tone(g[5]));
  const light: Point3 = [px, py, pz + 0.2];
  if (cert) lamp(K, ...light, cert, yp, { r: 0.22 });
  return light;
}
