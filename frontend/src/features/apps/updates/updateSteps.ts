/**
 * @file updateSteps.ts
 * @description Which of the update's four steps a job is in: Back up, Download, Swap in and Check it is healthy. The job's own numbers decide (backend internal/updates/flow.go: 3 backing up, 8 downloading, 50 restarting with the new images, which also waits for health, 75 going back, 100 done), so Swap in counts as done once the restart began and the health wait is the current step. An update that failed before it restarted anything stops at the step it was in; one that failed after went back to the old images. Pure, so every progress value and ending is tested without a screen.
 * Used by: ReviewUpdateDialog.
 */
import type { Job } from '@/api';
import { swapStage } from '@/pictures/swap/model';

export type UpdateStepId = 'backup' | 'download' | 'swap' | 'health';

export const STEP_ORDER: readonly UpdateStepId[] = ['backup', 'download', 'swap', 'health'];

export type StepState = 'done' | 'current' | 'todo';

export interface UpdateProgress {
  /** The state of each step, by id. */
  steps: Record<UpdateStepId, StepState>;
  /** How the job stands: still going, finished well, put the old images back (going back or gone back), or stopped before it changed anything. */
  ending: 'running' | 'updated' | 'went-back' | 'failed';
  /** True while the old images are being put back. */
  goingBack: boolean;
}

const ended = (job: Pick<Job, 'status'>) => job.status === 'succeeded' || job.status === 'failed' || job.status === 'cancelled';

export function updateProgress(job: Pick<Job, 'kind' | 'status' | 'progress' | 'message'> | null | undefined): UpdateProgress {
  const steps: Record<UpdateStepId, StepState> = { backup: 'todo', download: 'todo', swap: 'todo', health: 'todo' };
  const stage = swapStage(job, 'update');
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
  if (stage === 'swapping') return finish('health', 'running');
  // Still before the restart: the numbers 3 (backing up) and 8 (downloading) say where.
  const where: UpdateStepId = !job || job.progress < 8 ? 'backup' : 'download';
  return finish(where, job && ended(job) ? 'failed' : 'running');
}
