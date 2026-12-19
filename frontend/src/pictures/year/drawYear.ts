/**
 * @file drawYear.ts
 * @description The box's year: four clay plinths in a row, one for each fact. Days up are thin slabs (one per month), updates are stacked containers in app colours, backups are a jar filled by the share that worked, apps are small bays. Each plinth is fitted into its quarter of the picture so it reads the same at 375 px. Still: nothing moves.
 * Used by: pictures/year/YearCanvas.tsx.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { container } from '../kit/container';
import { fitBox, type Bounds3 } from '@frameer/clay/fit';
import { appColour, yardPalette, type ColourKey, type YardPalette } from '../kit/palette';
import { jar } from '../kit/things';
import type { YearModel } from './model';

const BOUNDS: Bounds3 = { minX: -0.75, maxX: 0.75, minY: -0.75, maxY: 0.75, minZ: 0, maxZ: 2.3 };
const UPDATE_COLOURS: ColourKey[] = ['blue', 'teal', 'purple', 'orange'];
const BAY_COLOURS: Array<[ColourKey, number, number]> = [
  ['blue', -0.5, -0.5],
  ['purple', 0.05, -0.5],
  ['teal', -0.5, 0.05],
  ['orange', 0.05, 0.05],
];

export function drawYear(c: CanvasRenderingContext2D, frame: ClayFrame, m: YearModel): boolean {
  const yp: YardPalette = 'hue' in frame.pal ? (frame.pal as YardPalette) : yardPalette(frame.pal);
  const g = yp.g;
  const cell = frame.w / 4;
  const { ox, oy, s } = fitBox(BOUNDS, cell, frame.h, 6);
  const at = (i: number) => new Clay(c, ox + i * cell, oy, s, yp);
  const plinth = (K: Clay) => {
    K.shadow(0, 0, 0, 1.25, 0.14);
    K.box(-0.75, -0.75, 0, 1.5, 1.5, 0.2, g[3]);
  };

  let K = at(0);
  plinth(K);
  for (let i = 0; i < m.slabs; i++) K.box(-0.5, -0.4, 0.2 + i * 0.075, 1.0, 0.8, 0.065, i % 2 ? g[1] : g[0]);

  K = at(1);
  plinth(K);
  for (let i = 0; i < m.containers; i++) container(K, -0.48, -0.23, 0.2 + i * 0.46, 0.95, appColour(UPDATE_COLOURS[i] ?? 'blue', yp), yp);

  K = at(2);
  plinth(K);
  jar(K, 0, 0, 0.2, 0.42, 1.1, m.jar, appColour('green', yp), yp);

  K = at(3);
  plinth(K);
  BAY_COLOURS.slice(0, m.bays).forEach(([key, x, y]) => container(K, x, y, 0.2, 0.5, appColour(key, yp), yp));
  return false;
}
