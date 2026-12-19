/**
 * @file ParcelCanvas.tsx
 * @description The clay canvas of the parcel. It remembers when the parcel (and, separately, its opening) was first drawn, so the bob and the flaps play from the first frame that shows them.
 * Used by: pictures/moments/index.tsx (lazily).
 */
import { useCallback, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import { drawParcel } from './drawParcel';

export function ParcelCanvas({ opened }: { opened: boolean }) {
  const clock = useRef<{ opened: boolean; since: number | null }>({ opened, since: null });
  const draw = useCallback<ClayDraw>(
    (ctx, frame) => {
      if (clock.current.opened !== opened) clock.current = { opened, since: null };
      clock.current.since ??= frame.now;
      return drawParcel(ctx, frame, { opened, since: clock.current.since });
    },
    [opened],
  );
  return <ClayPicture draw={draw} version={opened} />;
}
