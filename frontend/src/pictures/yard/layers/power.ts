/**
 * @file power.ts
 * @description A restart as a power cut. While Yard cannot reach the box during a restart it knows of (`power: 'dark'`) a dark wash lies over the yard and every light, the office's too, is off. While the box is waking (`'waking'`, uptime under 15 minutes) an app's light stays off until the app runs; the moment it does, its lamp comes on with a glow that fades in over 600 ms. Reduced motion shows the states as such, with no fade. `lampLit` is asked by drawYard for each bay and for the office; `drawPower` is the wash and the fade, last.
 * Used by: pictures/yard/drawYard.ts.
 */
import { eventProgress } from '../../kit/motion';
import { lamp } from '../../kit/pieces';
import { SLOTS } from '../layout';
import type { LayerArgs } from './types';

/** How long a lamp's glow takes to come up when an app starts running again. */
export const GLOW_MS = 600;
/** How dark the wash is on light paper and on dark paper (the dark picture has less to lose). */
const WASH_LIGHT = 0.55;
const WASH_DARK = 0.35;
/** The height of one container level (kit/pieces.ts `bay`, whose top container the lamp sits on). */
const LEVEL = 0.46;

/** Whether the light of an app's bay (or of 'office') is on. */
export function lampLit(a: LayerArgs, slug: string): boolean {
  const { power, bays } = a.model;
  if (power === 'dark') return false;
  if (power === 'waking' && slug !== 'office') {
    const b = bays.find((x) => x?.slug === slug);
    return b?.state === 'running';
  }
  return true;
}

/** Draws the power cut over the finished picture (last). Returns true while a lamp's glow is still coming up. */
export function drawPower(a: LayerArgs): boolean {
  const { model, c, yp, frame } = a;
  if (model.power === 'dark') {
    c.save();
    c.globalCompositeOperation = 'source-atop';
    c.fillStyle = `rgba(${yp.shade},${yp.dark ? WASH_DARK : WASH_LIGHT})`;
    c.fillRect(0, 0, c.canvas.width, c.canvas.height);
    c.restore();
    return false;
  }
  if (model.power !== 'waking') return false;

  // A bay that now runs lights its lamp with a glow that grows; once grown, the bay's own lamp (if it shows one) takes over.
  let fading = false;
  model.bays.forEach((b, i) => {
    const at = SLOTS[i];
    if (!b || !at || b.state !== 'running') return;
    const p = eventProgress(a.seen(`lit:${b.slug}`), frame.now, GLOW_MS, frame.reduced);
    if (p >= 1) return;
    fading = true;
    const top = Math.min(b.containers, 2) - 1;
    lamp(a.K, at[0] + 1.0, at[1] + 0.5 + 0.36, top * LEVEL + 0.52, 'ok', yp, { glow: p });
  });
  return fading;
}
