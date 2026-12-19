/**
 * @file index.tsx
 * @description The yard picture features use: a sized box that renders before the canvas chunk arrives. It is the one picture that speaks for a whole screen, so it is an image with a generated label (the same words the attention strip carries); a screen that has its own words around it can ask for `decorative`.
 * Used by: features/overview (OverviewPicture), the morning card, the first-run wizard.
 */
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';
import { yardLabel, type YardModel } from './model';

const Canvas = lazyPicture<{ model: YardModel; hour?: number }>(() => import('./YardCanvas').then((m) => ({ default: m.YardCanvas })));

export function YardPicture({ model, hour, className, decorative = false }: { model: YardModel; hour?: number; className?: string; decorative?: boolean }) {
  return (
    <PictureBox label={decorative ? undefined : yardLabel(model)} className={className}>
      <Canvas model={model} hour={hour} />
    </PictureBox>
  );
}
