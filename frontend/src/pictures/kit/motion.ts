/**
 * @file motion.ts
 * @description The clocks of the pictures: the 2.2 s beat of the Yard mark, how long a lasting state plays before it rests (6 s) and how long a crane lifts a restarting app (60 s), an ease, and how far an event has come. Events are measured from the first frame that drew them, and reduced motion always shows the finished state.
 * Used by: every scene that plays an event.
 */

export const BEAT_MS = 2200;
export const REST_MS = 6000;
export const LIFT_MAX_MS = 60000;

/** 0..1..0 over one beat, in step with the mark. */
export function beat(now: number): number {
  return 0.5 - 0.5 * Math.cos((2 * Math.PI * now) / BEAT_MS);
}

/** Ease in and out (cubic), clamped. */
export function easeInOut(p: number): number {
  const f = Math.max(0, Math.min(1, p));
  return f < 0.5 ? 4 * f * f * f : 1 - Math.pow(-2 * f + 2, 3) / 2;
}

/** How far an event has come, 0..1. 1 with reduced motion, or when the event has no start. */
export function eventProgress(start: number | null, now: number, ms: number, reduced: boolean): number {
  if (reduced || start === null) return 1;
  return Math.max(0, Math.min(1, (now - start) / ms));
}
