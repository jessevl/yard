/**
 * @file index.tsx
 * @description The clean-up picture as a sized box: 120 px high, decoration only; the dialog's "Freed X" line carries the meaning. The canvas loads lazily, so the clay kit stays out of the entry chunk.
 * Used by: features/docker/CleanUp (ResultDialog).
 */
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';

const CleanupCanvas = lazyPicture<{ crates: number }>(() => import('./CleanupCanvas').then((m) => ({ default: m.CleanupCanvas })));

export function CleanupPicture({ crates, className = '' }: { crates: number; className?: string }) {
  return (
    <PictureBox className={`h-[120px] w-full ${className}`}>
      <CleanupCanvas crates={crates} />
    </PictureBox>
  );
}
