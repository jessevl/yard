/**
 * @file FirstRunCanvas.tsx
 * @description The clay canvas of the first-run picture. It keeps the time the stage changed in a ref, so the newest part grows in from the first frame that shows the stage, and takes the real yard from the stores for the finished stage.
 * Used by: pictures/firstrun/index.tsx (lazily).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import type { ColourKey } from '../kit/palette';
import { useYardModel } from '../yard/useYardModel';
import { drawFirstRun, jarCount } from './drawFirstRun';
import type { FirstRunStage } from './stage';

export function FirstRunCanvas({ stage, disks, app }: { stage: FirstRunStage; disks: number; app: ColourKey | null }) {
  const yard = useYardModel();
  const change = useRef<{ stage: FirstRunStage; at: number | null }>({ stage, at: null });
  const draw = useCallback<ClayDraw>(
    (ctx, frame) => {
      // The first frame of a new stage starts its growth; the first stage ever drawn stands complete (a reload resumes mid-way).
      if (change.current.stage !== stage) change.current = { stage, at: frame.now };
      return drawFirstRun(ctx, frame, { stage, disks, app, changedAt: change.current.at, yard });
    },
    [stage, disks, app, yard],
  );
  return <ClayPicture draw={draw} version={JSON.stringify({ stage, jars: jarCount(disks), app, yard: stage === 'done' ? yard : null })} />;
}
