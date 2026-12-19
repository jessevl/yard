/**
 * @file index.tsx
 * @description The start screen's picture: containers stacking while Yard starts. A 160 x 120 decoration; the words ("Starting Yard…") sit beside it in the page. The canvas loads lazily.
 * Used by: shell/RootLayout.tsx.
 */
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';

const Canvas = lazyPicture(() => import('./StackingCanvas'));

export function StackingPicture({ className = '' }: { className?: string }) {
  return (
    <PictureBox className={`h-[120px] w-[160px] ${className}`}>
      <Canvas />
    </PictureBox>
  );
}
