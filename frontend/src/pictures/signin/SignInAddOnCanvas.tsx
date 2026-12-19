/**
 * @file SignInAddOnCanvas.tsx
 * @description One sign-in add-on as a clay picture. Not `alive`: the add-ons already float in CSS, so no visitors or lean on top.
 * Used by: the lazy SignInAddOn in index.tsx.
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import { drawAddOn, type AddOnKind } from './drawAddOn';

export function SignInAddOnCanvas({ kind }: { kind: AddOnKind }) {
  const draw = useCallback<ClayDraw>((ctx, frame) => drawAddOn(ctx, frame, kind), [kind]);
  return <ClayPicture draw={draw} version={kind} alive={false} />;
}
