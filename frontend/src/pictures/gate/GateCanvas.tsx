/**
 * @file GateCanvas.tsx
 * @description The canvas of the gate picture: the colours of the apps whose update waits, drawn once and still.
 * Used by: pictures/gate/index (lazy).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import type { ColourKey } from '@/pictures/kit/palette';
import { drawGate } from './drawGate';

export function GateCanvas({ crates }: { crates: readonly ColourKey[] }) {
  const draw = useCallback<ClayDraw>((c, frame) => drawGate(c, frame, crates), [crates]);
  return <ClayPicture draw={draw} version={crates.join(',')} />;
}
