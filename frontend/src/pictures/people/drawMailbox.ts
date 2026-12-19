/**
 * @file drawMailbox.ts
 * @description One person's mailbox on its post, fitted into its box (92 by 110 on the People page): the flag up in the person's colour when their folder has something new, a brass knob on the admin's. Still, so the draw returns false.
 * Used by: pictures/people/MailboxCanvas.
 */
import { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import { fitBox } from '@frameer/clay/fit';
import { appColour, yardPalette } from '@/pictures/kit/palette';
import { mailbox } from '@/pictures/kit/things';
import type { MailboxModel } from './model';

export function drawMailbox(c: CanvasRenderingContext2D, frame: ClayFrame, m: MailboxModel): boolean {
  const yp = yardPalette(frame.pal);
  const f = fitBox({ minX: -0.3, maxX: 0.5, minY: -0.2, maxY: 0.25, minZ: 0, maxZ: 1.2 }, frame.w, frame.h, 6);
  const K = new Clay(c, f.ox, f.oy, f.s, frame.pal);
  mailbox(K, -0.1, 0, yp, { flag: m.flag, colour: appColour(m.hue, yp), admin: m.admin });
  return false;
}
