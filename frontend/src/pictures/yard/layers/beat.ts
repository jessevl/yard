/**
 * @file beat.ts
 * @description The crane works with the Yard mark: while Yard is busy and no container is being lifted, the hook rises and settles on the mark's 2.2 s beat, measured from the same clock (`performance.now()`), so the mark in the rail and the crane move together. When the crane has a container to lift, or with reduced motion, it returns null and drawYard places the hook.
 * Used by: pictures/yard/drawYard.ts.
 */
import { beat } from '../../kit/motion';
import { CRANE } from '../layout';
import type { LayerArgs } from './types';

/** How far the hook rises and settles. */
const SWING = 0.3;

/** The crane hook's x and z while the beat moves it, or null to let drawYard place it (a lift in progress, rest, or reduced motion). */
export function craneHook(a: LayerArgs): { x: number; z: number } | null {
  if (!a.model.working || a.model.crane || a.frame.reduced) return null;
  return { x: CRANE.restX, z: CRANE.restZ - SWING * beat(a.frame.now) };
}
