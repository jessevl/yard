/**
 * @file index.tsx
 * @description The pictures of Yard's small moments as features use them: the parcel after an update, the container off its bay for an error and the keycaps over the shortcuts sheet. Each is a sized decoration whose canvas loads lazily, so the error screen and the shell do not pull the clay kit into the entry chunk.
 * Used by: features/overview/ParcelCard.tsx, shell/AppShell.tsx, shell/RootLayout.tsx, shell/ShortcutsDialog.tsx.
 */
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';

const Parcel = lazyPicture<{ opened: boolean }>(() => import('./ParcelCanvas').then((m) => ({ default: m.ParcelCanvas })));
const Slipped = lazyPicture<object>(() => import('./SimpleCanvases').then((m) => ({ default: m.SlippedCanvas })));
const Keys = lazyPicture<object>(() => import('./SimpleCanvases').then((m) => ({ default: m.KeysCanvas })));

export function ParcelPicture({ opened, className }: { opened: boolean; className?: string }) {
  return (
    <PictureBox className={className}>
      <Parcel opened={opened} />
    </PictureBox>
  );
}

export function SlippedPicture({ className }: { className?: string }) {
  return (
    <PictureBox className={className}>
      <Slipped />
    </PictureBox>
  );
}

export function KeysPicture({ className }: { className?: string }) {
  return (
    <PictureBox className={className}>
      <Keys />
    </PictureBox>
  );
}
