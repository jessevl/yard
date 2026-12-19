/**
 * @file BuildCanvas.tsx
 * @description The canvas of the build picture. It remembers the moment each stage was first drawn (so the planks and walls play from there) and the last stage before a failure (so the half-built container stays as far as it got).
 * Used by: pictures/build/index (lazy).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import type { ColourKey } from '@/pictures/kit/palette';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawBuild, type BuildDrawModel } from './drawBuild';
import type { BuildStage } from './model';

export function BuildCanvas({ stage, colour }: { stage: BuildStage; colour: ColourKey }) {
  const since = useRef<{ stage: BuildStage; at: number } | null>(null);
  const reached = useRef<BuildDrawModel['reached']>(undefined);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (since.current?.stage !== stage) {
        if (since.current && since.current.stage !== 'done' && since.current.stage !== 'failed') reached.current = since.current.stage;
        since.current = { stage, at: frame.now };
      }
      const m: BuildDrawModel = { stage, colour, seenStage: since.current.at, reached: reached.current };
      return drawBuild(c, frame, m);
    },
    [stage, colour],
  );
  return <ClayPicture draw={draw} version={`${stage}|${colour}`} />;
}
