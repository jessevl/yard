/**
 * @file StackingCanvas.tsx
 * @description The clay canvas of the start screen's stacking containers. It is never `live`; the draw asks for frames itself while the drop plays, which ends with the screen.
 * Used by: pictures/loading/index.tsx (lazily).
 */
import { ClayPicture } from '../kit/ClayPicture';
import { drawStacking } from './drawStacking';

// React.lazy needs a default export.
// eslint-disable-next-line no-restricted-syntax
export default function StackingCanvas() {
  return <ClayPicture draw={drawStacking} version="stacking" alive={false} />;
}
