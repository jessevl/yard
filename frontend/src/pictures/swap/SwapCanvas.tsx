/**
 * @file SwapCanvas.tsx
 * @description The canvas of the update swap picture. It remembers the moment each stage was first drawn, so the 2.4 s swap plays from the moment the app restarts (or, off screen, from the first frame that shows it).
 * Used by: pictures/swap/index (lazy).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import type { ColourKey } from '@/pictures/kit/palette';
import { drawSwap } from './drawSwap';
import type { SwapStage } from './model';

export function SwapCanvas({ stage, colour }: { stage: SwapStage; colour: ColourKey }) {
  const since = useRef<{ stage: SwapStage; at: number } | null>(null);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (since.current?.stage !== stage) since.current = { stage, at: frame.now };
      return drawSwap(c, frame, { stage, colour, seenStage: since.current.at });
    },
    [stage, colour],
  );
  return <ClayPicture draw={draw} version={`${stage}|${colour}`} />;
}
