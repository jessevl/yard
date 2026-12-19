/**
 * @file moveText.ts
 * @description What a move says in words (docs/api/moves.md): what it moves, from where to where, its state as a status with an icon and a word, the step list for its kind, time left and "about" durations, which moves a disk is in, and the plan's problems. Pure, so every sentence is tested without a screen.
 * Used by: the Moves page and panel, the disk cards, the plan sheet, the remove dialog and the Storage pane's count.
 */
import type { Move, MovePhase } from '@/api';
import type { Status } from '@/ui/status';

/** Last path segment: where a source or a destination is called. */
export function baseName(path: string): string {
  const parts = path.split('/').filter(Boolean);
  return parts[parts.length - 1] ?? path;
}

/** The id a move row has in the URL, so it can be selected beside the parts of a disk. */
export const moveRowId = (id: string) => `move~${id}`;

/** The disk's name as the plan knew it, else its serial. */
export function moveDiskName(move: Pick<Move, 'plan'>, serial: string): string {
  return move.plan?.disks.find((d) => d.serial === serial)?.name ?? serial;
}

/** What is moved: the app's files, a folder's name, or the copied-in folders by name. */
export function moveWhat(move: Pick<Move, 'kind' | 'sources' | 'plan' | 'app'>): string {
  if (move.kind === 'app-files') return `${move.plan?.appStops[0] ?? move.app} files`;
  if (move.kind === 'app-state') return `${move.plan?.appStops[0] ?? move.app}’s app data`;
  const names = move.sources.map(baseName);
  if (names.length <= 1) return names[0] ?? 'Files';
  return `${names[0]} and ${names.length - 1} more`;
}

/** "Lighthouse files from system to data1". */
export function moveTitle(move: Move): string {
  return `${moveWhat(move)} from ${moveDiskName(move, move.sourceDisk)} to ${moveDiskName(move, move.destDisk)}`;
}

/** Moves that are waiting, running or paused: the ones still to finish. */
export function isOpen(move: Pick<Move, 'state'>): boolean {
  return ['queued', 'running', 'paused', 'verifying', 'switching'].includes(move.state);
}

/** The count at the Storage pane's Moves item: running and queued moves. */
export function runningCount(moves: readonly Move[]): number {
  return moves.filter((m) => ['queued', 'running', 'verifying', 'switching'].includes(m.state)).length;
}

/** The open moves that read from or write to a disk. */
export function movesOnDisk(moves: readonly Move[] | null, serial: string): Move[] {
  return (moves ?? []).filter((m) => isOpen(m) && (m.sourceDisk === serial || m.destDisk === serial));
}

const PHASE_WORDS: Partial<Record<MovePhase, string>> = {
  prepare: 'Getting ready',
  copy: 'Copying',
  'copy-again': 'Copying again',
  'stop-app': 'Stopping the app',
  'last-pass': 'Last pass',
  verify: 'Checking',
  switch: 'Switching',
  finish: 'Finishing',
};

/** The state as a status chip: always an icon and a word. */
export function moveStatus(move: Pick<Move, 'state' | 'phase' | 'report'>): Status {
  switch (move.state) {
    case 'queued':
      return { tone: 'neutral', icon: 'dot', label: 'Waiting for the disk' };
    case 'paused':
      return { tone: 'warn', icon: 'stop', label: 'Paused' };
    case 'done':
      return { tone: 'ok', icon: 'check', label: 'Done' };
    case 'cancelled':
      return { tone: 'neutral', icon: 'x', label: 'Cancelled' };
    case 'failed':
      return { tone: 'bad', icon: 'x', label: move.report && move.report.differenceCount > 0 ? 'Check found differences' : 'Failed' };
    case 'verifying':
      return { tone: 'info', icon: 'spin', label: 'Checking' };
    case 'switching':
      return { tone: 'info', icon: 'spin', label: 'Switching' };
    case 'running':
      return { tone: 'info', icon: 'spin', label: PHASE_WORDS[move.phase as MovePhase] ?? 'Running' };
    default:
      return { tone: 'neutral', icon: 'dot', label: 'Planned' };
  }
}

/** "about 2 hours" or "about 12 minutes": what the plan says it takes. */
export function aboutDuration(seconds: number): string {
  if (seconds < 60) return 'under a minute';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `about ${minutes} minute${minutes === 1 ? '' : 's'}`;
  const hours = Math.round(seconds / 3600);
  if (hours < 48) return `about ${hours} hour${hours === 1 ? '' : 's'}`;
  const days = Math.round(seconds / 86400);
  return `about ${days} days`;
}

/** "2 h 10 min left", "5 min left", "under a minute left". */
export function timeLeft(seconds: number): string {
  if (seconds < 60) return 'under a minute left';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min left`;
  const hours = Math.floor(minutes / 60);
  return `${hours} h ${minutes % 60} min left`;
}

/** "42%", with "time left" when the move reports it. */
export function progressText(move: Pick<Move, 'state' | 'progress'>): string {
  const p = move.progress;
  if (!p || move.state === 'queued' || move.state === 'planned') return '';
  const eta = p.etaSeconds > 0 && move.state === 'running' ? ` · ${timeLeft(p.etaSeconds)}` : '';
  return `${Math.min(100, Math.max(0, p.percent))}%${eta}`;
}

export interface StepDef {
  id: string;
  label: string;
  /** The move's phase this step is. */
  phase: MovePhase;
}

const APP_STEPS: readonly StepDef[] = [
    { id: 'copy', label: 'Copy', phase: 'copy' },
    { id: 'copy-again', label: 'Copy again', phase: 'copy-again' },
    { id: 'stop-app', label: 'Stop the app', phase: 'stop-app' },
    { id: 'last-pass', label: 'Last pass', phase: 'last-pass' },
    { id: 'verify', label: 'Check', phase: 'verify' },
    { id: 'switch', label: 'Switch', phase: 'switch' },
    { id: 'finish', label: 'Start the app', phase: 'finish' },
    { id: 'done', label: 'Done', phase: 'done' },
  ];

const STEPS: Record<Move['kind'], readonly StepDef[]> = {
  'copy-in': [
    { id: 'copy', label: 'Copy', phase: 'copy' },
    { id: 'verify', label: 'Check', phase: 'verify' },
    { id: 'done', label: 'Done', phase: 'done' },
  ],
  folder: [
    { id: 'copy', label: 'Copy', phase: 'copy' },
    { id: 'copy-again', label: 'Copy again', phase: 'copy-again' },
    { id: 'verify', label: 'Check', phase: 'verify' },
    { id: 'switch', label: 'Switch', phase: 'switch' },
    { id: 'done', label: 'Done', phase: 'done' },
  ],
  'app-files': APP_STEPS,
  'app-state': APP_STEPS,
};

const ORDER: readonly MovePhase[] = ['prepare', 'copy', 'copy-again', 'stop-app', 'last-pass', 'verify', 'switch', 'finish', 'done'];

export type StepState = 'done' | 'now' | 'later';

/** The step list of a move with where it is: steps before the phase are done, the phase is now, the rest wait. A finished move has every step done. */
export function stepsOf(move: Pick<Move, 'kind' | 'phase' | 'state'>): { step: StepDef; state: StepState }[] {
  const at = move.state === 'done' ? ORDER.length : Math.max(1, ORDER.indexOf((move.phase || 'prepare') as MovePhase));
  return STEPS[move.kind].map((step) => {
    const index = ORDER.indexOf(step.phase);
    return { step, state: index < at ? 'done' : index === at ? 'now' : 'later' };
  });
}

/** A plan's free-space line for one disk: "+12 GB free after" is built by the sheet from these. */
export function planBlocked(move: Move | null): boolean {
  return !move?.plan || !move.plan.ok || move.plan.disks.some((d) => !d.fits);
}

/** The disk's own problem words when the plan has none of its own but a disk does not fit. */
export function planProblems(move: Move): string[] {
  const plan = move.plan;
  if (!plan) return [];
  const own = [...plan.problems];
  for (const d of plan.disks) if (!d.fits && !own.some((p) => p.includes(d.name))) own.push(`${d.name} does not have the room.`);
  return own;
}

/** The day a later move took an old copy back into use, as "9 Nov 2026". */
export function reusedSince(iso: string | undefined): string {
  const date = iso ? new Date(iso) : null;
  if (!date || Number.isNaN(date.getTime())) return 'a later move';
  return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
}

/** True when the old copy can be removed: a finished folder or app move whose check passed and whose source is still there. */
export function canRemoveSource(move: Move): boolean {
  return move.state === 'done' && move.kind !== 'copy-in' && !!move.report?.verified && !move.report.sourceRemoved && !move.report.removing && !move.report.sourceReused && !move.report.noOldCopy;
}
