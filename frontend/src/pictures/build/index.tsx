/**
 * @file index.tsx
 * @description The build picture as a sized, decorative box: an app built in place while it deploys. The words (status line, progress bar, log) stay in the page. The canvas loads lazily so the clay kit stays out of the entry chunk.
 * Used by: features/apps/compose/DeployProgress.
 */
import type { Job } from '@/api';
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { ColourKey } from '@/pictures/kit/palette';
import { buildStage, type BuildStage } from './model';

const BuildCanvas = lazyPicture<{ stage: BuildStage; colour: ColourKey }>(() => import('./BuildCanvas').then((m) => ({ default: m.BuildCanvas })));

export function BuildPicture({ job, colour, className }: { job: Pick<Job, 'status' | 'progress'> | null | undefined; colour: ColourKey; className?: string }) {
  return (
    <PictureBox className={className}>
      <BuildCanvas stage={buildStage(job)} colour={colour} />
    </PictureBox>
  );
}
