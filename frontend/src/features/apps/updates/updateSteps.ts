/**
 * @file updateSteps.ts
 * @description Progress through Back up, Download, Swap in and Check it is healthy. The job gives the current step and History confirms a rollback.
 * Used by: ReviewUpdateDialog.
 */
import { isFinished, type Job, type RunResult } from '@/api';
import { swapStage } from '@/pictures/swap/model';

export type UpdateStepId = 'backup' | 'download' | 'swap' | 'health';

export const STEP_ORDER: readonly UpdateStepId[] = ['backup', 'download', 'swap', 'health'];

export type StepState = 'done' | 'current' | 'todo';

export interface UpdateProgress {
  /** The state of each step, by id. */
  steps: Record<UpdateStepId, StepState>;
  /** A failed job stays failed until History confirms it went back. */
  ending: 'running' | 'updated' | 'went-back' | 'failed';
  /** True while the old images are being put back. */
  goingBack: boolean;
}

export function updateProgress(job: Pick<Job, 'kind' | 'status' | 'progress' | 'message'> | null | undefined, result?: RunResult): UpdateProgress {
  const steps: Record<UpdateStepId, StepState> = { backup: 'todo', download: 'todo', swap: 'todo', health: 'todo' };
  const stage = swapStage(job, 'update', result);
  const finish = (current: UpdateStepId | null, ending: UpdateProgress['ending'], goingBack = false): UpdateProgress => {
    const at = current ? STEP_ORDER.indexOf(current) : STEP_ORDER.length;
    STEP_ORDER.forEach((id, i) => {
      steps[id] = i < at ? 'done' : i === at ? 'current' : 'todo';
    });
    return { steps, ending, goingBack };
  };

  if (stage === 'done') return finish(null, 'updated');
  if (stage === 'back') return finish('health', 'went-back', true);
  if (stage === 'restored') return finish('health', 'went-back');
  if (stage === 'failed') return finish('health', 'failed');
  if (stage === 'swapping') return finish('health', 'running');
  // Still before the restart: the numbers 3 (backing up) and 8 (downloading) say where.
  const where: UpdateStepId = !job || job.progress < 8 ? 'backup' : 'download';
  return finish(where, job && isFinished(job) ? 'failed' : 'running');
}
