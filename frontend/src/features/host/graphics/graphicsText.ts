/**
 * @file graphicsText.ts
 * @description What the pages say about the graphics card's state: one word with its tone, the sentence under it, and the one thing a person can do about it.
 * Used by: GraphicsParts, CompassPage.
 */
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import type { GraphicsStatus } from '@/api';
import { isSettingUp } from '@/stores/graphicsStore';

interface GraphicsView {
  tone: StatusTone;
  word: string;
  /** The word where a phone's row has no room next to the button; the sentence under it says the rest. */
  short?: string;
  text: string;
  /** The button: what it opens, its words and its full name for a screen reader. */
  action?: { opens: 'setup' | 'log' | 'restart'; label: string; name: string };
}

const WORD: Record<GraphicsStatus['state'], { tone: StatusTone; word: string; short?: string }> = {
  none: { tone: 'quiet', word: 'None' },
  tooOld: { tone: 'quiet', word: 'Too old' },
  unsupported: { tone: 'quiet', word: 'Set up by hand' },
  driverOld: { tone: 'warn', word: 'Old driver' },
  driverMissing: { tone: 'quiet', word: 'Not set up' },
  toolkitMissing: { tone: 'quiet', word: 'Not set up' },
  notRunning: { tone: 'bad', word: 'Not running' },
  restart: { tone: 'warn', word: 'Restart needed', short: 'Needed' },
  ready: { tone: 'ok', word: 'Ready' },
};

/** There is a card and something to say about it: it is not simply ready. */
export function needsWords(status: GraphicsStatus | null): boolean {
  return status !== null && status.card !== null && status.state !== 'ready';
}

const NAME = 'Set up graphics card';

export function graphicsView(status: GraphicsStatus): GraphicsView {
  if (isSettingUp(status)) {
    return { tone: 'quiet', word: 'Setting up', text: 'Yard is installing what the card needs. This takes a few minutes, and your apps keep running.', action: { opens: 'log', label: 'Show log', name: 'Show log of the graphics card setup' } };
  }
  if (status.job) {
    const why = status.job.status === 'cancelled' ? 'The setup was cut off before it finished.' : (status.job.error ?? 'The setup did not finish.');
    return { tone: 'bad', word: 'Setup failed', short: 'Failed', text: why, action: status.canSetUp ? { opens: 'setup', label: 'Try again', name: `Try again: ${NAME.toLowerCase()}` } : undefined };
  }
  const view: GraphicsView = { ...WORD[status.state], text: status.message };
  if (status.state === 'restart') view.action = { opens: 'restart', label: 'Restart…', name: 'Restart… the server' };
  else if (status.canSetUp) view.action = { opens: 'setup', label: 'Set up…', name: `Set up… ${NAME.slice(7)}` };
  return view;
}
