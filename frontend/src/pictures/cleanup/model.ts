/**
 * @file model.ts
 * @description How many crates the clean-up picture carries off: one per item removed, at most five, and none when nothing was removed or freed (the dialog then says "Nothing needed removing" and shows no picture). Pure, so the dialog can import it without pulling the clay kit.
 * Used by: pictures/cleanup/index, features/docker/CleanUp.
 */
import { capped } from '@/pictures/kit/steps';

export const MAX_CRATES = 5;

/** The crates for a prune result: its removed items (at least one when only space was freed), 0 when nothing happened. */
export function cratesFor(result: { removed: readonly unknown[]; freed: number }): number {
  if (result.removed.length === 0 && result.freed <= 0) return 0;
  return capped(Math.max(1, result.removed.length), MAX_CRATES);
}
