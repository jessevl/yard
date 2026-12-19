/**
 * @file MailboxCanvas.tsx
 * @description The clay canvas of one mailbox. Still: it repaints only when the flag, the colour or the admin's knob changes.
 * Used by: pictures/people/index (lazy).
 */
import { useCallback } from 'react';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '@/pictures/kit/ClayPicture';
import { drawMailbox } from './drawMailbox';
import type { MailboxModel } from './model';

export function MailboxCanvas({ model }: { model: MailboxModel }) {
  const draw = useCallback<ClayDraw>((c, frame) => drawMailbox(c, frame, model), [model]);
  return <ClayPicture draw={draw} version={`${model.flag}|${model.hue}|${model.admin}`} />;
}
