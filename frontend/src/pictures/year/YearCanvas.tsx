/**
 * @file YearCanvas.tsx
 * @description The clay canvas of the box's year. Still; the model is the version, so it repaints only when a count's step changes.
 * Used by: pictures/year/index.tsx (lazily).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import { drawYear } from './drawYear';
import type { YearModel } from './model';

export function YearCanvas({ model }: { model: YearModel }) {
  const draw = useCallback<ClayDraw>((ctx, frame) => drawYear(ctx, frame, model), [model]);
  return <ClayPicture draw={draw} version={model} />;
}
