/**
 * @file drawEmpty.ts
 * @description The clay pictures of Yard's empty states: one still scene per kind of emptiness, fitted to the slot Frameer gives an EmptyState (168 x 120, 128 x 92 or 88 x 64) so nothing is cut at 375 px. Eight scenes: a slab with one dashed bay (folder), the crane's hook come down empty (search), the van parked by its gate (quiet), three containers stacked neatly (clear), a mailbox with its flag down (mail), and the three dashed "what is coming" scenes for apps, backups and people. All are still: they return false.
 * Used by: pictures/empty/EmptyCanvas.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '../kit/container';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { server, tower, van } from '../kit/machines';
import { appColour, yardPalette, type YardPalette } from '../kit/palette';
import { gatePosts, ghost, ground } from '../kit/pieces';
import { sub } from '@frameer/clay/shapes';
import { mailbox } from '../kit/things';

export type EmptySceneName = 'folder' | 'search' | 'quiet' | 'clear' | 'mail' | 'apps' | 'backups' | 'people';
export type EmptySize = 'full' | 'panel' | 'compact';

/** The margin around a scene, smaller in the smaller slots so the picture keeps its size. */
const PAD: Record<EmptySize, number> = { full: 8, panel: 6, compact: 4 };

/** The scene's footprint in yard units, for `fitBox`. */
const BOUNDS: Record<EmptySceneName, Bounds3> = {
  folder: { minX: 0, maxX: 2.4, minY: 0, maxY: 1.4, minZ: -0.2, maxZ: 0.6 },
  search: { minX: -1.2, maxX: 1.15, minY: -0.6, maxY: 0.6, minZ: -0.2, maxZ: 1.85 },
  quiet: { minX: -0.9, maxX: 0.9, minY: -0.5, maxY: 0.5, minZ: -0.2, maxZ: 0.75 },
  clear: { minX: -0.9, maxX: 0.9, minY: -0.6, maxY: 0.6, minZ: -0.2, maxZ: 1.45 },
  mail: { minX: -0.4, maxX: 0.5, minY: -0.3, maxY: 0.35, minZ: 0, maxZ: 1.1 },
  apps: { minX: 0, maxX: 3.4, minY: 0, maxY: 2.0, minZ: -0.2, maxZ: 0.6 },
  backups: { minX: -0.6, maxX: 2.7, minY: -0.45, maxY: 0.6, minZ: 0, maxZ: 1.45 },
  people: { minX: -1.3, maxX: 1.4, minY: -0.5, maxY: 0.6, minZ: 0, maxZ: 1.1 },
};

/** The kit's Yard palette: the frame's own when it already is one (tests), else read from the tokens. */
function paletteOf(frame: ClayFrame): YardPalette {
  return 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
}

/** Draws one empty-state picture in the frame; always false (nothing moves). */
export function drawEmpty(c: CanvasRenderingContext2D, frame: ClayFrame, scene: EmptySceneName, size: EmptySize): boolean {
  const yp = paletteOf(frame);
  const { ox, oy, s } = fitBox(BOUNDS[scene], frame.w, frame.h, PAD[size]);
  SCENES[scene](new Clay(c, ox, oy, s, frame.pal), c, yp);
  return false;
}

const SCENES: Record<EmptySceneName, (K: Clay, c: CanvasRenderingContext2D, yp: YardPalette) => void> = {
  // A slab with one dashed bay: a folder with nothing in it yet.
  folder(K, _c, yp) {
    ground(K, 0, 0, 2.4, 1.4, yp, { bays: [[0.55, 0.45, 1.3, 0.6]] });
    ghost(K, 0.65, 0.5, 0, 1.1, yp);
  },
  // The hook comes down empty to the slab: nothing found.
  search(K, _c, yp) {
    ground(K, -1.2, -0.6, 1.9, 1.2, yp);
    tower(K, 0.4, 0, 1.6, -0.7, 0.25, yp);
  },
  // The van parked by its gate, engine off: nothing has happened lately.
  quiet(K, _c, yp) {
    ground(K, -0.9, -0.5, 1.8, 1.0, yp);
    gatePosts(K, -0.7, 0.62, 0.38, yp);
    van(K, -0.47, -0.23, 0, yp);
  },
  // Three containers stacked neatly, no lights: all clear.
  clear(K, _c, yp) {
    ground(K, -0.9, -0.6, 1.8, 1.2, yp);
    container(K, -0.48, -0.23, 0, 0.95, appColour('blue', yp), yp);
    container(K, -0.48, -0.23, 0.46, 0.95, appColour('teal', yp), yp);
    container(K, -0.48, -0.23, 0.92, 0.95, appColour('gray', yp), yp);
  },
  // One mailbox, flag down: nothing shared yet.
  mail(K, _c, yp) {
    mailbox(K, 0, 0, yp, { flag: false, colour: appColour('gray', yp) });
  },
  // No apps yet: three dashed containers on marked bays.
  apps(K, _c, yp) {
    ground(K, 0, 0, 3.4, 2.0, yp, { bays: [[0.3, 0.25, 1.3, 0.6], [1.85, 0.25, 1.3, 0.6], [0.3, 1.15, 1.3, 0.6]] });
    ghost(K, 0.4, 0.3, 0, 1.1, yp);
    ghost(K, 1.95, 0.3, 0, 1.1, yp);
    ghost(K, 0.4, 1.2, 0, 1.1, yp);
  },
  // No backups yet: the box, a dashed USB disk and a dashed off-site cloud.
  backups(K, c, yp) {
    server(sub(K, -0.6, -0.2, 0, 0.8), 0, 0, 0, yp, { state: 'ok', mode: 'problems' });
    ghost(K, 0.8, 0, 0, 0.8, yp, 0.5, 0.22);
    c.save();
    c.setLineDash([4, 4]);
    c.strokeStyle = yp.g[4];
    c.lineWidth = 1.3;
    for (const [x, y, z, r] of [[2.1, -0.3, 0.9, 0.24], [2.4, -0.4, 0.95, 0.22], [2.25, -0.35, 1.1, 0.3]] as const) {
      const [cx, cy] = K.p(x, y, z);
      c.beginPath();
      c.arc(cx, cy, r * K.s, 0, Math.PI * 2);
      c.stroke();
    }
    c.restore();
  },
  // Only you so far: your mailbox (the admin's brass knob) and two dashed ones.
  people(K, _c, yp) {
    mailbox(K, -1.0, 0.3, yp, { flag: false, colour: appColour('blue', yp), admin: true });
    mailbox(K, 0.1, 0, yp, { flag: false, colour: yp.g[4], ghost: true });
    mailbox(K, 1.0, -0.3, yp, { flag: false, colour: yp.g[4], ghost: true });
  },
};
