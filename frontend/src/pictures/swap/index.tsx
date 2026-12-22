/**
 * @file index.tsx
 * @description The update swap as a sized, decorative box: the crane exchanging an app's old container for the new one while an update runs. The words (the job's progress and outcome) stay in the page. The canvas loads lazily.
 * Used by: features/apps/updates/UpdatesCard (RunNotice).
 */
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { ColourKey } from '@/pictures/kit/palette';
import type { SwapStage } from './model';

const SwapCanvas = lazyPicture<{ stage: SwapStage; colour: ColourKey }>(() => import('./SwapCanvas').then((m) => ({ default: m.SwapCanvas })));

export function SwapPicture({ stage, colour, className }: { stage: SwapStage; colour: ColourKey; className?: string }) {
  return (
    <PictureBox className={className}>
      <SwapCanvas stage={stage} colour={colour} />
    </PictureBox>
  );
}
