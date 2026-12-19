/**
 * @file LayersCanvas.tsx
 * @description The canvas of a backup's layers. When a new restore point appears while it is shown, the newest slab settles on top from the first frame that draws it.
 * Used by: pictures/backups/index (lazy).
 */
import { useCallback, useEffect, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawLayers } from './drawLayers';
import type { LayersModel } from './model';

export function LayersCanvas({ model }: { model: LayersModel }) {
  const before = useRef(model.points);
  const pending = useRef(false);
  const landedAt = useRef<number | null>(null);
  useEffect(() => {
    if (model.points > before.current) pending.current = true;
    before.current = model.points;
  }, [model.points]);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (pending.current) {
        pending.current = false;
        landedAt.current = frame.now;
      }
      return drawLayers(c, frame, model, landedAt.current);
    },
    [model],
  );
  return <ClayPicture draw={draw} version={JSON.stringify(model)} />;
}
