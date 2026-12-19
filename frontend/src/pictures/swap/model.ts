/**
 * @file model.ts
 * @description Which part of an update a job is in: waiting (backing up, downloading; the new crate waits on the van), swapping (the crane exchanges the containers), done, or back (a rollback, or an update that failed and went back to the old images). Pure, so every progress value, status and rollback message is tested without a canvas.
 * Used by: pictures/swap (index and canvas), features/apps/updates/UpdatesCard.
 */
import type { Job } from '@/api';

/** `restored` is `back` once it has ended: the old images are running again. */
export type SwapStage = 'waiting' | 'swapping' | 'done' | 'back' | 'restored';

/** The progress at which the update job restarts the app with the new images. */
export const SWAP_AT = 50;

/**
 * `runKind` is what the person asked for; it decides the stage while the job record has not arrived yet.
 * An update that failed before it restarted anything is still waiting; one that failed after went back to the old images.
 */
export function swapStage(job: Pick<Job, 'kind' | 'status' | 'progress' | 'message'> | null | undefined, runKind: 'update' | 'rollback' = 'update'): SwapStage {
  const ended = job ? job.status === 'succeeded' || job.status === 'failed' || job.status === 'cancelled' : false;
  if (runKind === 'rollback' || job?.kind === 'app.rollback') return ended && job?.status === 'succeeded' ? 'restored' : 'back';
  if (!job) return 'waiting';
  if (job.status === 'succeeded' || job.progress >= 100) return 'done';
  if (job.message.startsWith('Going back')) return job.status === 'running' ? 'back' : 'restored';
  if (job.status === 'failed' || job.status === 'cancelled') return job.progress >= SWAP_AT ? 'restored' : 'waiting';
  return job.progress >= SWAP_AT ? 'swapping' : 'waiting';
}
