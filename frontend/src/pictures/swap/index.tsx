/**
 * @file index.tsx
 * @description The update swap as a sized, decorative box: the crane exchanging an app's old container for the new one while an update runs. The words (the job's progress and outcome) stay in the page. The canvas loads lazily.
 * Used by: features/apps/updates/UpdatesCard (RunNotice, so also ReviewUpdateDialog).
 */
import type { Job } from '@/api';
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { ColourKey } from '@/pictures/kit/palette';
import { swapStage, type SwapStage } from './model';

const SwapCanvas = lazyPicture<{ stage: SwapStage; colour: ColourKey }>(() => import('./SwapCanvas').then((m) => ({ default: m.SwapCanvas })));

export function SwapPicture({ job, runKind, colour, className }: { job: Pick<Job, 'kind' | 'status' | 'progress' | 'message'> | null | undefined; runKind: 'update' | 'rollback'; colour: ColourKey; className?: string }) {
  return (
    <PictureBox className={className}>
      <SwapCanvas stage={swapStage(job, runKind)} colour={colour} />
    </PictureBox>
  );
}
