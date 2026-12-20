/**
 * @file compassText.ts
 * @description Host › Compass's words and numbers: what each function, process and model is called in the apps' words with its line icon, and the formats for milliseconds, rates, tokens, watts and time left.
 * Used by: the Compass page's sections.
 */
import type { Point } from '@/api';
import type { LineName } from '@/icons/LineIcon';

/** Each function in the apps' words, with its icon and the app that asks for it. */
const FUNCTIONS: Record<string, { label: string; icon: LineName; app: string }> = {
  'text/summary': { label: 'Summaries', icon: 'text', app: 'Lighthouse' },
  'text/cover': { label: 'Front page', icon: 'today', app: 'Lighthouse' },
  'text/section': { label: 'Section intros', icon: 'heading', app: 'Lighthouse' },
  'text/digest': { label: 'While you were away', icon: 'recent', app: 'Lighthouse' },
  'text/translate': { label: 'Translation', icon: 'globe', app: 'Lighthouse' },
  'text/file_facts': { label: 'File facts', icon: 'file', app: 'Drift' },
  'text/rewrite': { label: 'Rewrite', icon: 'fileedit', app: 'Drift' },
  'text/thread_gist': { label: 'Thread gist', icon: 'mail', app: 'Harbour' },
  'text/mail_line': { label: 'Mail lines', icon: 'inbox', app: 'Harbour' },
  'text/recipe': { label: 'Recipes', icon: 'listchecks', app: 'Harbour' },
  'text/quick_replies': { label: 'Quick replies', icon: 'send', app: 'Harbour' },
  'embed/text': { label: 'Text search', icon: 'search', app: 'Drift, Lighthouse' },
  'embed/image': { label: 'Picture search', icon: 'photos', app: 'Drift' },
  faces: { label: 'Faces', icon: 'people', app: 'Drift' },
  speak: { label: 'Read aloud', icon: 'sound', app: 'Lighthouse' },
};

export function functionInfo(name: string): { label: string; icon: LineName; app: string } {
  return FUNCTIONS[name] ?? { label: name.replace(/^text\//, '').replace(/_/g, ' '), icon: 'sparkle', app: '' };
}

/** Compass's processes. */
const COMPONENTS: Record<string, { label: string; icon: LineName }> = {
  gateway: { label: 'Gateway', icon: 'server' },
  chat: { label: 'Writing model', icon: 'sparkle' },
  embed: { label: 'Search model', icon: 'search' },
  worker: { label: 'Pictures', icon: 'photos' },
  voice: { label: 'Voice, English', icon: 'sound' },
  voice_nl: { label: 'Voice, Dutch', icon: 'sound' },
};

export function componentInfo(name: string): { label: string; icon: LineName } {
  return COMPONENTS[name] ?? { label: name, icon: 'cpu' };
}

/** What each model is for, in the apps' words (as the loading list says it). */
export const FEATURE: Record<string, string> = {
  text: 'Writing',
  vision: 'Reading pictures',
  embed_text: 'Search',
  embed_image: 'Picture search',
  voice: 'Voice, English',
  voice_nl: 'Voice, Dutch',
  faces: 'Faces',
};

export const MODEL_ICON: Record<string, LineName> = {
  text: 'sparkle',
  vision: 'aperture',
  embed_text: 'search',
  embed_image: 'photos',
  voice: 'sound',
  voice_nl: 'sound',
  faces: 'people',
};

/** Milliseconds as a person reads them: 420 ms, 3.4 s, 2.1 min. */
export function formatMs(ms: number | null | undefined): string {
  if (ms === null || ms === undefined) return '—';
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
  // Compass's histograms end at 5 minutes: anything there only says "at least".
  if (ms >= 300_000) return 'over 5 min';
  return `${(ms / 60_000).toFixed(1)} min`;
}

/** A count in a short form: 950, 12.4k, 3.1M. */
export function formatCount(n: number): string {
  if (n < 1000) return String(Math.round(n));
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}

/** A rate per minute: "0.4/min", "36/min". */
export function formatPerMin(v: number): string {
  if (v === 0) return '0/min';
  return `${v < 10 ? v.toFixed(1) : Math.round(v)}/min`;
}

export function formatWatts(v: number | null | undefined): string {
  return v === null || v === undefined ? '—' : `${v < 10 ? v.toFixed(1) : Math.round(v)} W`;
}

/** Seconds left: "40 s", "3 min", "1 h 10 min". */
export function formatEta(s: number): string {
  if (s < 60) return `${Math.max(1, Math.round(s))} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`;
}

/** A share 0..1 as a whole percent ("38%"), "<1%" for a sliver. */
export function formatShare(v: number): string {
  if (v > 0 && v < 0.01) return '<1%';
  return `${Math.round(v * 100)}%`;
}

export const WINDOW_WORDS: Record<string, string> = { '1h': 'the last hour', '24h': 'the last 24 hours', '7d': 'the last 7 days', start: 'since Compass started' };

/** Averages points into `bins` equal spans from `from` to `to` (seconds), so a quiet function's per-minute counts (mostly 0 or 1) read as a trend, not a comb. Empty spans are left out. */
export function binned(points: readonly Point[], from: number, to: number, bins = 24): { points: Point[]; step: number } {
  const step = Math.max(1, (to - from) / bins);
  const sums = new Array<number>(bins).fill(0);
  const counts = new Array<number>(bins).fill(0);
  for (const [t, v] of points) {
    const i = Math.min(bins - 1, Math.max(0, Math.floor((t - from) / step)));
    sums[i] = (sums[i] ?? 0) + v;
    counts[i] = (counts[i] ?? 0) + 1;
  }
  const out: Point[] = [];
  sums.forEach((sum, i) => {
    const n = counts[i] ?? 0;
    if (n > 0) out.push([from + (i + 0.5) * step, sum / n]);
  });
  return { points: out, step };
}
