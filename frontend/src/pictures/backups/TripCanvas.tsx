/**
 * @file TripCanvas.tsx
 * @description The canvas of the trip. It keeps the moment this run (or this failure) was first drawn, so the van's lap or its stop plays from there and then rests.
 * Used by: pictures/backups/index (lazy).
 */
import { useCallback, useEffect, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawTrip, type TripModel } from './drawTrip';

export function TripCanvas({ model }: { model: TripModel }) {
  const seen = useRef<number | null>(null);
  // A run turning into a failure is a new event.
  useEffect(() => {
    seen.current = null;
  }, [model.failed]);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      seen.current ??= frame.now;
      return drawTrip(c, frame, model, seen.current);
    },
    [model],
  );
  return <ClayPicture draw={draw} version={JSON.stringify(model)} />;
}
