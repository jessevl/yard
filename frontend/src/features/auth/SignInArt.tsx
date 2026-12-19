/**
 * @file SignInArt.tsx
 * @description The right half of the sign-in screen, as Frameer's `AuthArt` (the coral field, the floating tiles and the caption) with Yard's own parts: the Yard mark in a coral square (AuthMarkTile, its container bobbing on its own) and six clay add-ons (four containers, a jar, a mailbox) as the tiles. Decorative only, so Frameer hides it from assistive tech and from narrow screens.
 * Based on drift@62684fe:frontend/src/features/auth/SignInArt.tsx.
 * Used by: YardAuthShell.
 */
import { AuthArt, type AuthTile } from '@frameer/shell/AuthShell';
import { AuthMarkTile } from '@frameer/shell/AuthParts';
import { SignInAddOn, type AddOnKind } from '@/pictures/signin';

const ADD_ONS: ReadonlyArray<{ kind: AddOnKind; x: string; y: string; size: number; rotate: number; delay: number }> = [
  { kind: 'container-orange', x: '8%', y: '16%', size: 84, rotate: -8, delay: 0 },
  { kind: 'mailbox', x: '70%', y: '12%', size: 70, rotate: 10, delay: 1.2 },
  { kind: 'container-purple', x: '74%', y: '60%', size: 92, rotate: -6, delay: 2.1 },
  { kind: 'container-blue', x: '6%', y: '64%', size: 66, rotate: 12, delay: 0.6 },
  { kind: 'jar', x: '36%', y: '80%', size: 58, rotate: -4, delay: 1.8 },
  { kind: 'container-teal', x: '66%', y: '36%', size: 52, rotate: 6, delay: 2.8 },
];

const TILES: readonly AuthTile[] = ADD_ONS.map(({ kind, ...tile }) => ({ ...tile, node: <SignInAddOn kind={kind} className="h-full w-full" /> }));

export function SignInArt() {
  return (
    <AuthArt tilesAbove tiles={TILES} caption="Apps, disks, backups and people. All on your box.">
      <AuthMarkTile app="yard" />
    </AuthArt>
  );
}
