/**
 * @file WayCanvas.tsx
 * @description The clay canvas of one way in. Still: it repaints only when the way's open or closed state, or the certificate's light, changes. The public gate also flashes its light once when a certificate was renewed since this browser last looked; the new dates are remembered after the flash is first drawn, so it does not come again.
 * Used by: pictures/network/index (lazy).
 */
import { useCallback, useMemo, useRef } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { useNetworkStore } from '@/stores/networkStore';
import { drawWay } from './drawWays';
import type { WayName, WaysModel } from './model';
import { readSeen, recordSeen, renewedSince } from './stamp';

export function WayCanvas({ way, model }: { way: WayName; model: WaysModel }) {
  const certificates = useNetworkStore((s) => s.certificates);
  // Compared once per reading of the certificates, before anything is recorded.
  const renewed = useMemo(() => way === 'public' && renewedSince(certificates, readSeen()), [way, certificates]);
  const started = useRef<number | null>(null);
  const recorded = useRef<unknown>(null);
  const draw = useCallback<ClayDraw>(
    (c, frame) => {
      if (way === 'public' && certificates) {
        if (renewed && started.current === null) started.current = frame.now;
        if (recorded.current !== certificates) {
          recorded.current = certificates;
          recordSeen(certificates);
        }
      }
      return drawWay(c, frame, way, model, renewed ? started.current : null);
    },
    [way, model, certificates, renewed],
  );
  return <ClayPicture draw={draw} version={`${way}|${model[way]}|${model.cert ?? ''}|${renewed ? 'renewed' : ''}`} />;
}
