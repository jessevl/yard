/**
 * @file backupVan.ts
 * @description The backup van: while a backup runs it leaves the gate and drives off along the front of the yard, over and over for as long as the run lasts, so a 03:00 backup is a van on the road. At evening and night a warm glow goes ahead of it. With reduced motion it is parked just outside the gate. It moves only while a backup runs.
 * Used by: pictures/yard/drawYard.ts.
 */
import { lateOf } from '@frameer/clay/draw';
import { van } from '../../kit/machines';
import { GATE, YD } from '../layout';
import type { LayerArgs } from './types';

/** One trip from the gate to the end of the road takes 9 s. */
export const TRIP_MS = 9000;
/** The road along the front edge; it ends early enough that the van stays inside the picture's bounds. */
const FROM_X = GATE.van.x;
const TO_X = 5.2;
/** With crates waiting, their van stands at the gate; this one starts beyond it so they never overlap. */
const FROM_X_CRATES = 2.85;
const ROAD_Y = YD + 0.4;

/** Draws the backup van (after the gate, before the weather). Returns true while it drives. */
export function drawBackupVan(a: LayerArgs): boolean {
  if (a.model.backup !== 'running') return false;
  const from = a.model.crates.length > 0 ? FROM_X_CRATES : FROM_X;
  const parked = a.frame.reduced;
  const p = parked ? 0 : ((a.frame.now - a.seen('backup:van')) % TRIP_MS) / TRIP_MS;
  const x = from + p * (TO_X - from);
  van(a.K, x, ROAD_Y, 0, a.yp, { body: a.yp.g[0] });
  if (lateOf(a.hour) && !parked) a.K.glow(x + 1.0, ROAD_Y + 0.2, 0.25, 0.9 * a.K.s, a.K.pal.warm, 0.4);
  return !parked;
}
