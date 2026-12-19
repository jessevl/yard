/**
 * @file model.ts
 * @description Which stage of a deploy a job is in: pulling the images (the floor is laid), creating and starting the containers (the walls rise), waiting for health, done, or failed. Pure, so every progress value and status is tested without a canvas.
 * Used by: pictures/build (index and canvas), features/apps/compose/DeployProgress.
 */
import type { Job } from '@/api';

export type BuildStage = 'pull' | 'create' | 'health' | 'done' | 'failed';

/** The progress where each running stage starts (the job's own numbers, docs/api/jobs.md). */
export const CREATE_AT = 55;
export const HEALTH_AT = 95;

/** No job yet (or it is queued) is the first stage: nothing has happened but the plot is marked. */
export function buildStage(job: Pick<Job, 'status' | 'progress'> | null | undefined): BuildStage {
  if (!job) return 'pull';
  if (job.status === 'succeeded') return 'done';
  if (job.status === 'failed' || job.status === 'cancelled') return 'failed';
  if (job.status === 'queued') return 'pull';
  if (job.progress >= HEALTH_AT) return 'health';
  if (job.progress >= CREATE_AT) return 'create';
  return 'pull';
}
