/**
 * @file drawYard.ts
 * @description The container yard of Overview: the slab with its marked bays, the fence, up to six bays of containers, the crane that lifts a restarting app, the office (the box), the gate with a van carrying the updates that wait, then the layers (trees, backup van, weather, dusk, floodlights, power) in a fixed order. Lights show only what needs a look. Still by design: it returns true only while an event plays (the lift of a restarting app, a lifted row, a layer), and reduced motion shows every event finished.
 * Used by: YardCanvas, and the first-run picture for its last stage.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitBox } from '@frameer/clay/fit';
import { dusk, lateOf } from '@frameer/clay/draw';
import { server, tower, van } from '../kit/machines';
import { LIFT_MAX_MS, easeInOut, eventProgress } from '../kit/motion';
import { appColour, yardPalette, type YardPalette } from '../kit/palette';
import { bay, container, fence, gatePosts, ground } from '../kit/pieces';
import { sub } from '@frameer/clay/shapes';
import { CRANE, GATE, OFFICE, SLOTS, YD, YW, yardBounds } from './layout';
import { drawBackupVan } from './layers/backupVan';
import { craneHook } from './layers/beat';
import { drawFloodlights } from './layers/floodlights';
import { drawPower, lampLit } from './layers/power';
import { drawTrees } from './layers/trees';
import type { LayerArgs } from './layers/types';
import { drawWeather } from './layers/weather';
import type { YardModel } from './model';

/** How high a hovered row lifts its container, and how long that takes. */
const HOVER_LIFT = 0.15;
const HOVER_MS = 200;
/** Where the lifted container is held once the 60 s are over, and the range it rises through before. */
const HOLD_LIFT = 0.4;
const CONTAINER_H = 0.46;

export interface DrawYardOptions {
  /** The hour to show (dusk, floodlights); the real hour by default. */
  hour?: number;
  /** The `frame.now` at which a named event was first asked for. Without it, every event starts on the frame that asks. */
  seen?: (key: string) => number;
  /** The Yard palette; read from the document's tokens by default (tests pass theirs). */
  yp?: YardPalette;
}

const BAY_MARKS: Array<[number, number, number, number]> = SLOTS.map(([x, y]) => [x - 0.1, y - 0.1, 1.3, 1.16]);

const isBack = (slot: number) => (SLOTS[slot]?.[1] ?? 0) < 1;

/** The height of a bay's top front container's top, so the crane's hook has something to hold. */
function stackTop(containers: number): number {
  const levels = containers > 2 ? 2 : containers;
  return Math.max(0, levels) * CONTAINER_H;
}

export function drawYard(c: CanvasRenderingContext2D, frame: ClayFrame, model: YardModel, o: DrawYardOptions = {}): boolean {
  const hour = o.hour ?? new Date().getHours() + new Date().getMinutes() / 60;
  const yp = o.yp ?? yardPalette(frame.pal);
  const { ox, oy, s } = fitBox(yardBounds(), frame.w, frame.h);
  const K = new Clay(c, ox, oy, s, yp);
  const seenAt = o.seen ?? (() => frame.now);
  const args: LayerArgs = { K, c, yp, model, frame, hour, seen: seenAt };
  let moving = false;

  ground(K, 0, 0, YW, YD, yp, { bays: BAY_MARKS });
  // Reading the apps: the empty slab with its dashed bays and the fence, nothing else.
  if (model.loading) {
    fence(K, YW, YD, yp);
    return false;
  }
  drawTrees(args);
  fence(K, YW, YD, yp);

  // The crane lifts the container of the app it works on; the lift plays for at most a minute, then holds still.
  let craneLift = 0;
  const craneBay = model.crane ? model.bays.find((b) => b?.slug === model.crane) : null;
  if (craneBay) {
    const start = seenAt(`lift:${craneBay.slug}`);
    const playing = !frame.reduced && frame.now - start < LIFT_MAX_MS;
    craneLift = playing ? 0.25 + 0.3 * (0.5 - 0.5 * Math.cos(frame.t / 900)) : HOLD_LIFT;
    if (playing) moving = true;
  }

  const liftOf = (slug: string): number => {
    if (slug === model.crane) return craneLift;
    if (model.hovered !== slug) return 0;
    const p = eventProgress(seenAt(`hover:${slug}`), frame.now, HOVER_MS, frame.reduced);
    if (p < 1) moving = true;
    return HOVER_LIFT * easeInOut(p);
  };
  const drawBay = (slot: number) => {
    const b = model.bays[slot];
    const at = SLOTS[slot];
    if (!b || !at) return;
    bay(K, at[0], at[1], b, yp, { mode: 'problems', liftTop: liftOf(b.slug), lampOn: lampLit(args, b.slug) });
  };

  SLOTS.forEach((_, i) => {
    if (isBack(i)) drawBay(i);
  });

  // The crane stands beside the back-right bay; the beat layer may move its hook, else it works the lift or rests.
  const beatHook = craneHook(args);
  let hook: { x: number; z: number } = { x: CRANE.restX, z: CRANE.restZ };
  if (beatHook) {
    hook = beatHook;
    moving = true;
  } else if (craneBay) {
    hook = { x: CRANE.workX, z: stackTop(craneBay.containers) + craneLift + CONTAINER_H };
  }
  tower(K, CRANE.x, CRANE.y, CRANE.height, hook.x, hook.z, yp);

  SLOTS.forEach((_, i) => {
    if (!isBack(i)) drawBay(i);
  });

  // The office: the box, by the gate; its light tells whether the box itself needs a look.
  server(sub(K, OFFICE.x, OFFICE.y, 0, OFFICE.k), 0, 0, 0, yp, { state: model.office ?? 'ok', mode: 'problems', power: lampLit(args, 'office') });

  // The gate on the front edge, and outside it the van with a crate for each update that waits.
  gatePosts(K, GATE.x0, GATE.x1, GATE.y, yp);
  if (model.crates.length > 0) {
    van(K, GATE.van.x, GATE.van.y, 0, yp, { body: yp.g[0] });
    model.crates.forEach((key, i) => {
      container(K, 1.78 + (i % 2) * 0.32, YD + 0.4, 0.58 + Math.floor(i / 2) * 0.24, 0.28, appColour(key, yp), yp, { d: 0.36, h: 0.24, decal: false });
    });
  }

  if (drawBackupVan(args)) moving = true;
  if (drawWeather(args)) moving = true;
  dusk(c, lateOf(hour), yp.dark);
  // With the power cut the floodlights are off too; drawPower's wash would only dim them.
  if (model.power !== 'dark' && drawFloodlights(args)) moving = true;
  if (drawPower(args)) moving = true;
  return moving && !frame.reduced;
}
