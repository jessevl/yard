/**
 * @file CleanupCanvas.tsx
 * @description The clay canvas of the clean-up picture. It remembers the first frame that drew it, so the carry-off plays once from there (and again only if the dialog is opened again).
 * Used by: pictures/cleanup/index (lazy).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawCleanup } from './drawCleanup';

export function CleanupCanvas({ crates }: { crates: number }) {
  const started = useRef<number | null>(null);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (started.current === null) started.current = frame.now;
      return drawCleanup(c, frame, crates, started.current);
    },
    [crates],
  );
  return <ClayPicture draw={draw} version={crates} />;
}
