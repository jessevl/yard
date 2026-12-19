/**
 * @file AppBayCanvas.tsx
 * @description The canvas of an app's bay picture. It keeps the moment a restart was first drawn, so the crane's lift runs for a minute from there and then holds still, and the moment a failure was first drawn, so its rain falls for 6 s and then rests.
 * Used by: pictures/bay/index (lazy).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawAppBay } from './drawAppBay';
import type { AppBayModel } from './model';

export function AppBayCanvas({ model }: { model: AppBayModel }) {
  const seen = useRef<number | null>(null);
  const rain = useRef<number | null>(null);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (!model.restarting) seen.current = null;
      else seen.current ??= frame.now;
      if (model.weather !== 'bad') rain.current = null;
      else rain.current ??= frame.now;
      return drawAppBay(c, frame, model, seen.current, rain.current);
    },
    [model],
  );
  return <ClayPicture draw={draw} version={JSON.stringify(model)} />;
}
