/**
 * @file index.tsx
 * @description The gate with its van as a sized, decorative box: one crate per app with an update waiting. The page's own heading and list say the same in words. The canvas loads lazily.
 * Used by: features/apps/updates/UpdatesPage.
 */
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { ColourKey } from '@/pictures/kit/palette';

const GateCanvas = lazyPicture<{ crates: readonly ColourKey[] }>(() => import('./GateCanvas').then((m) => ({ default: m.GateCanvas })));

export function GatePicture({ crates, className }: { crates: readonly ColourKey[]; className?: string }) {
  return (
    <PictureBox className={className}>
      <GateCanvas crates={crates} />
    </PictureBox>
  );
}
