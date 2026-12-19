/**
 * @file index.tsx
 * @description The sign-in add-on as the feature uses it: a sized, decorative box whose clay canvas loads lazily, so the sign-in page stays in the entry chunk and the clay kit does not.
 * Used by: features/auth/SignInArt.
 */
import type { CSSProperties } from 'react';
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';
import type { AddOnKind } from './drawAddOn';

export type { AddOnKind } from './drawAddOn';

const Canvas = lazyPicture<{ kind: AddOnKind }>(() => import('./SignInAddOnCanvas').then((m) => ({ default: m.SignInAddOnCanvas })));

export function SignInAddOn({ kind, className, style }: { kind: AddOnKind; className?: string; style?: CSSProperties }) {
  return (
    <PictureBox className={className} style={style}>
      <Canvas kind={kind} />
    </PictureBox>
  );
}
