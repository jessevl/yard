/**
 * @file SimpleCanvases.tsx
 * @description The clay canvases of the two still moments: the container off its bay and the keycaps. The keycaps are not `alive` (a key should not lean away from the hand that presses it).
 * Used by: pictures/moments/index.tsx (lazily).
 */
import { ClayPicture } from '../kit/ClayPicture';
import { drawKeys } from './drawKeys';
import { drawSlipped } from './drawSlipped';

export function SlippedCanvas() {
  return <ClayPicture draw={drawSlipped} version="slipped" />;
}

export function KeysCanvas() {
  return <ClayPicture draw={drawKeys} version="keys" alive={false} />;
}
