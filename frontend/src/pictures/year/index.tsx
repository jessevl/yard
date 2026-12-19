/**
 * @file index.tsx
 * @description The box's year as features use it: a sized decoration whose canvas loads lazily. The numbers sit under it in the page, so the picture is hidden from screen readers.
 * Used by: features/overview/YearCard.tsx.
 */
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';
import type { YearModel } from './model';

const Canvas = lazyPicture<{ model: YearModel }>(() => import('./YearCanvas').then((m) => ({ default: m.YearCanvas })));

export function YearPicture({ model, className }: { model: YearModel; className?: string }) {
  return (
    <PictureBox className={className}>
      <Canvas model={model} />
    </PictureBox>
  );
}
