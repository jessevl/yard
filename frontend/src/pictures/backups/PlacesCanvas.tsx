/**
 * @file PlacesCanvas.tsx
 * @description The canvas of the three places. It repaints only when a light or a dashed state changes.
 * Used by: pictures/backups/index (lazy).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawPlaces } from './drawPlaces';
import type { Place } from './model';

export function PlacesCanvas({ places }: { places: readonly Place[] }) {
  const draw = useCallback<ClayDraw>((c, frame) => drawPlaces(c, frame, places), [places]);
  // The words change with the clock; only the lights and the dashes are drawn.
  return <ClayPicture draw={draw} version={places.map((p) => `${p.key}:${p.lamp}:${p.present}`).join('|')} />;
}
