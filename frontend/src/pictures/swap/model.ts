/**
 * @file model.ts
 * @description The stage of an update or rollback, from the job and its matching History result.
 * Used by: pictures/swap (index and canvas), features/apps/updates/UpdatesCard.
 */
import type { Job, RunResult } from '@/api';

/** `restored` is `back` once it has ended: the old images are running again. */
export type SwapStage = 'waiting' | 'swapping' | 'done' | 'back' | 'restored' | 'failed';

/** The progress at which the update job restarts the app with the new images. */
export const SWAP_AT = 50;

/**
 * `runKind` is what the person asked for; it decides the stage while the job record has not arrived yet.
 * A failed update keeps its last progress message even if going back also failed.
 * Only the History record for this job confirms that the old images and any backup came back.
 */
export function swapStage(
  job: Pick<Job, 'kind' | 'status' | 'progress' | 'message'> | null | undefined,
  runKind: 'update' | 'rollback' = 'update',
  result?: RunResult,
): SwapStage {
  if (runKind === 'rollback' || job?.kind === 'app.rollback') return job?.status === 'succeeded' ? 'restored' : 'back';
  if (!job) return 'waiting';
  if (job.status === 'failed' || job.status === 'cancelled') {
    if (result === 'rolled_back') return 'restored';
    if (result === 'rollback_failed' || job.progress >= SWAP_AT) return 'failed';
    return 'waiting';
  }
  if (job.status === 'succeeded' || job.progress >= 100) return 'done';
  if (job.message.startsWith('Going back')) return 'back';
  return job.progress >= SWAP_AT ? 'swapping' : 'waiting';
}
