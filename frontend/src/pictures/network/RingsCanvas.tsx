/**
 * @file RingsCanvas.tsx
 * @description The clay canvas of the rings of reach. Still: it repaints when a route is added, removed, opened to the internet or closed, or an app's colour changes.
 * Used by: pictures/network/index (lazy).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawRings } from './drawRings';
import type { RingsModel } from './model';

export function RingsCanvas({ model }: { model: RingsModel }) {
  const draw = useCallback<ClayDraw>((c, frame) => drawRings(c, frame, model), [model]);
  return <ClayPicture draw={draw} version={model.routes.map((r) => `${r.colour}${r.public ? '+' : ''}`).join(',')} />;
}
