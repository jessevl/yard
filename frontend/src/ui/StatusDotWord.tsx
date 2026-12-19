/**
 * @file StatusDotWord.tsx
 * @description A Yard `Status` (tone, icon, word) drawn as Frameer's StatusWord: the dot in the tone's colour and always the word. Info and neutral both read as the quiet gray, since a thing that is only in progress is not good or bad news.
 * Used by: the Apps list, Pre-built apps, the first-run apps step and the Storage screens (disk cards, rows, panel).
 */
import { StatusWord, type StatusTone } from '@frameer/components/ui/StatusWord';
import type { Status, Tone } from './status';

const TONE: Record<Tone, StatusTone> = { ok: 'ok', warn: 'warn', bad: 'bad', info: 'quiet', neutral: 'quiet' };

export function StatusDotWord({ status }: { status: Status }) {
  return <StatusWord tone={TONE[status.tone]}>{status.label}</StatusWord>;
}
