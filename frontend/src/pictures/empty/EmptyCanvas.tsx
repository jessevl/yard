/**
 * @file EmptyCanvas.tsx
 * @description The clay canvas of one empty-state scene. Still: the picture draws once per theme or size and never asks for more frames.
 * Used by: pictures/empty/index.tsx (lazily).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import { drawEmpty, type EmptySceneName, type EmptySize } from './drawEmpty';

// React.lazy needs a default export.
// eslint-disable-next-line no-restricted-syntax
export default function EmptyCanvas({ scene, size }: { scene: EmptySceneName; size: EmptySize }) {
  const draw = useCallback<ClayDraw>((c, frame) => drawEmpty(c, frame, scene, size), [scene, size]);
  return <ClayPicture draw={draw} version={`${scene}|${size}`} />;
}
