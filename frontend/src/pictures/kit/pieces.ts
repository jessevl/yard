/**
 * @file pieces.ts
 * @description The yard's everyday pieces: status lamps, the ghost outline of what is coming, the ground slab, the fence, the gate posts and a bay (one app's stack of containers with its light on the top one). Lights show only what needs you in `problems` mode; in-progress is a warm white light, a stopped app a grey bead.
 * Used by: the yard, app, deploy, update, empty, first-run and settings pictures.
 */
import type { Clay, Point3 } from '@frameer/clay/clay';
import { mix } from '@frameer/icons/palette';
import { container } from './container';
import type { BayModel } from './model';
import { appColour, rgbOf, type YardPalette } from './palette';

export { container } from './container';

export type Lamp = 'ok' | 'warn' | 'bad' | 'busy' | 'off';
export type LampMode = 'all' | 'problems';

/**
 * A status lamp: a small bead with a soft halo. `off` is a grey bead, `busy` is warm white, and in `problems` mode a green one
 * is not drawn. `glow` (0..1) scales the halo so a caller can flash or fade it; the lamp keeps no clock of its own.
 */
export function lamp(K: Clay, x: number, y: number, z: number, kind: Lamp, yp: YardPalette, o: { r?: number; mode?: LampMode; glow?: number } = {}): void {
  if (kind === 'off') {
    K.sphere(x, y, z, 0.055, yp.g[4]);
    return;
  }
  if ((o.mode ?? 'all') === 'problems' && kind === 'ok') return;
  const colour = kind === 'busy' ? yp.lit : yp[kind];
  const rgb = kind === 'busy' ? K.pal.warm : rgbOf(colour, K.pal.warm);
  const halo = 0.35 * Math.max(0, Math.min(1, o.glow ?? 1));
  if (halo > 0) K.glow(x, y, z, (o.r ?? 0.32) * K.s, rgb, halo);
  K.sphere(x, y, z, 0.06, colour);
}

/** A dashed outline where a container will go. */
export function ghost(K: Clay, x: number, y: number, z: number, L: number, yp: YardPalette, d = 0.46, h = 0.46): void {
  const c = K.c;
  c.save();
  c.setLineDash([4, 4]);
  c.strokeStyle = yp.g[4];
  c.lineWidth = 1.2;
  K.path([[x, y + d, z], [x + L, y + d, z], [x + L, y, z], [x + L, y, z + h], [x, y, z + h], [x, y + d, z + h]]);
  c.stroke();
  c.beginPath();
  c.moveTo(...K.p(x, y + d, z + h));
  c.lineTo(...K.p(x + L, y + d, z + h));
  c.lineTo(...K.p(x + L, y + d, z));
  c.moveTo(...K.p(x + L, y + d, z + h));
  c.lineTo(...K.p(x + L, y, z + h));
  c.stroke();
  c.restore();
}

/** The yard's ground: a paved slab with faint, dashed bay markings (`bays` as [x, y, w, d]). */
export function ground(K: Clay, x: number, y: number, w: number, d: number, yp: YardPalette, o: { bays?: Array<[number, number, number, number]> } = {}): void {
  const g = yp.g;
  const top = K.pal.dark ? g[3] : g[1];
  K.box(x, y, -0.2, w, d, 0.2, mix(top, g[4], 0.3));
  K.poly([[x, y, 0], [x + w, y, 0], [x + w, y + d, 0], [x, y + d, 0]], top);
  const c = K.c;
  for (const [bx, by, bw, bd] of o.bays ?? []) {
    c.save();
    c.setLineDash([3, 4]);
    c.globalAlpha = 0.6;
    K.path([[bx, by, 0], [bx + bw, by, 0], [bx + bw, by + bd, 0], [bx, by + bd, 0]]);
    c.strokeStyle = g[4];
    c.lineWidth = 1;
    c.stroke();
    c.restore();
  }
}

/**
 * The fence along the back and left edges of a w by d yard: posts and a rail. `upTo` (0..1) draws that share of the posts,
 * in order, with the rail only as far as the last post (the first run raises the fence).
 */
export function fence(K: Clay, w: number, d: number, yp: YardPalette, o: { upTo?: number } = {}): void {
  const fc = mix(yp.g[3], yp.g[4], 0.5);
  const xs: number[] = [];
  const ys: number[] = [];
  for (let x = 0.15; x < w; x += 0.42) xs.push(x);
  for (let y = 0.15; y < d; y += 0.42) ys.push(y);
  const share = Math.max(0, Math.min(1, o.upTo ?? 1));
  const n = Math.round(share * (xs.length + ys.length));
  const nx = Math.min(n, xs.length);
  const ny = Math.max(0, n - xs.length);
  xs.slice(0, nx).forEach((x) => K.line([x, 0.02, 0], [x, 0.02, 0.26], fc, 1.2));
  ys.slice(0, ny).forEach((y) => K.line([0.02, y, 0], [0.02, y, 0.26], fc, 1.2));
  const railX = nx === xs.length ? w : (xs[nx - 1] ?? 0);
  const railY = ny === ys.length ? d : (ys[ny - 1] ?? 0);
  if (nx > 0) K.line([0, 0.02, 0.2], [railX, 0.02, 0.2], fc, 1);
  if (ny > 0) K.line([0.02, 0, 0.2], [0.02, railY, 0.2], fc, 1);
}

/** The two posts of the gate on the front edge (y), from x0 to x1. */
export function gatePosts(K: Clay, x0: number, x1: number, y: number, yp: YardPalette): void {
  K.box(x0, y, 0, 0.08, 0.08, 0.55, yp.g[5]);
  K.box(x1, y, 0, 0.08, 0.08, 0.55, yp.g[5]);
}

const LAMP_OF: Record<BayModel['state'], Lamp> = { running: 'ok', warn: 'warn', failed: 'bad', busy: 'busy', stopped: 'off' };

/**
 * One app's bay at (x, y): up to 4 containers in the app's colour, the front row first (two high), then behind. The top front
 * container carries the app's light and rises by `liftTop` (a crane or a hovered row). Returns that container's lamp spot, or
 * null when the bay holds nothing.
 */
export function bay(K: Clay, x: number, y: number, b: BayModel, yp: YardPalette, o: { mode: LampMode; liftTop?: number; lampOn?: boolean }): Point3 | null {
  const n = Math.max(0, Math.min(4, b.containers));
  if (n === 0) return null;
  const colour = appColour(b.colour, yp);
  K.shadow(x + 0.55, y + 0.5, 0, 0.95, 0.12);
  const cs: Array<{ row: number; lvl: number }> = [];
  for (let k = 0; k < n; k++) cs.push({ row: n > 2 && k >= 2 ? 0 : 1, lvl: n > 2 ? k % 2 : k });
  cs.sort((p, q) => p.row - q.row || p.lvl - q.lvl);
  let top = -1;
  cs.forEach((q, i) => {
    if (q.row === 1 && (top < 0 || q.lvl > (cs[top]?.lvl ?? 0))) top = i;
  });
  let spot: Point3 | null = null;
  cs.forEach((q, i) => {
    const isTop = i === top;
    const z = q.lvl * 0.46 + (isTop ? (o.liftTop ?? 0) : 0);
    const at = container(K, x, y + (q.row ? 0.5 : 0), z, 1.1, colour, yp, { off: b.state === 'stopped' });
    if (isTop) {
      spot = at;
      if (o.lampOn !== false) lamp(K, at[0], at[1], at[2], LAMP_OF[b.state], yp, { mode: o.mode });
    }
  });
  return spot;
}
