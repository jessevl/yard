/**
 * @file statusTone.ts
 * @description Maps Yard's status (tone, icon, label) onto Frameer's StatusWord: a dot and a word, with blue and gray both quiet.
 * Used by: the Overview cards.
 */
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import type { Status } from '@/ui/status';

export function wordTone(status: Status): StatusTone {
  if (status.tone === 'ok' || status.tone === 'warn' || status.tone === 'bad') return status.tone;
  return 'quiet';
}
