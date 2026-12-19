/**
 * @file MovePanel.tsx
 * @description One move in the side panel: what it moves and between which disks, its steps (Copy, Copy again, Stop the app, Last pass, Check, Switch, Start the app, Done) with where it is, Pause, Resume and Cancel, the files a failed check listed with "Copy these again", and, when done, the report and "Remove the old copy". Every state shows an icon and a word.
 * Used by: the Moves page and the Disks page, through the shell's side panel slot.
 */
import { useState } from 'react';
import type { Move } from '@/api';
import { Check, Clock, Folder, HardDrive, Loader2, Pause, Play, Trash2, X } from '@/icons/chrome';
import { formatBytes, formatRate } from '@/lib/format';
import { canRemoveSource, moveDiskName, moveStatus, moveTitle, progressText, reusedSince, stepsOf } from '@/lib/moveText';
import { useMovesStore } from '@/stores/movesStore';
import { DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Meter } from '@/ui/Meter';
import { RemoveOldCopyDialog } from '@/ui/moves/RemoveOldCopyDialog';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';

const STEP_WORDS = { done: 'Done', now: 'Now', later: 'Waiting' } as const;

function Steps({ move }: { move: Move }) {
  return (
    <ol aria-label="Steps" className="m-0 flex list-none flex-col gap-1 p-0">
      {stepsOf(move).map(({ step, state }) => (
        <li key={step.id} aria-current={state === 'now' ? 'step' : undefined} className={`flex min-h-8 items-center gap-2.5 px-1 text-[13px] ${state === 'later' ? 'text-[var(--ink-2)]' : 'text-[var(--ink)]'}`}>
          <span className="flex h-5 w-5 flex-shrink-0 items-center justify-center">
            {state === 'done' ? (
              <Check className="h-4 w-4" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} />
            ) : state === 'now' && move.state !== 'paused' && move.state !== 'failed' && move.state !== 'cancelled' ? (
              <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />
            ) : (
              <span className="h-2 w-2 rounded-full bg-[var(--paper-3)] shadow-[inset_0_0_0_1.5px_var(--ink-2)]" aria-hidden="true" />
            )}
          </span>
          <span className={state === 'now' ? 'font-semibold' : ''}>{step.label}</span>
          <span className="ml-auto text-xs text-[var(--ink-2)]">{STEP_WORDS[state]}</span>
        </li>
      ))}
    </ol>
  );
}

function Differences({ move }: { move: Move }) {
  const resume = useMovesStore((s) => s.resume);
  const report = move.report;
  if (!report || report.differenceCount === 0 || move.state !== 'failed') return null;
  return (
    <PanelSection title="The check found differences">
      <PanelNote>
        {report.differenceCount.toLocaleString('en-GB')} {report.differenceCount === 1 ? 'file is' : 'files are'} not the same in the copy. The originals were not touched.
      </PanelNote>
      <ul aria-label="Files that differ" className="m-0 max-h-48 list-none overflow-y-auto rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] p-2 text-[12px]">
        {report.differences.slice(0, 50).map((d) => (
          <li key={d.path} className="flex gap-2 py-0.5">
            <span className="min-w-0 flex-1 truncate font-mono" title={d.path}>
              {d.path}
            </span>
            <span className="flex-shrink-0 text-[var(--ink-2)]">{{ missing: 'missing', content: 'different', metadata: 'time or owner', link: 'link' }[d.kind]}</span>
          </li>
        ))}
        {report.differenceCount > 50 ? <li className="pt-1 text-[var(--ink-2)]">and {(report.differenceCount - 50).toLocaleString('en-GB')} more</li> : null}
      </ul>
      <button type="button" className={`${OUTLINE_BUTTON} self-start`} onClick={() => void resume(move.id)}>
        <Play className="h-4 w-4" aria-hidden="true" />
        Copy these again
      </button>
    </PanelSection>
  );
}

export function MovePanel({ move }: { move: Move }) {
  const { pause, resume, cancel, actionError } = useMovesStore();
  const [removing, setRemoving] = useState(false);
  const status = moveStatus(move);
  const report = move.report;
  const running = move.state === 'running' || move.state === 'verifying';
  const open = ['queued', 'running', 'paused', 'verifying', 'switching'].includes(move.state);
  const text = progressText(move);
  const percent = move.progress?.percent ?? 0;
  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="move-panel">
      <p className="text-[13.5px] leading-normal text-[var(--ink)]">{moveTitle(move)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <StatusChip status={status} />
        {text ? <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">{text}</span> : null}
      </div>
      {running || move.state === 'paused' ? <Meter percent={percent} size="lg" label={`${moveTitle(move)}, ${percent} percent`} /> : null}
      {move.error && (move.state === 'failed' || move.state === 'paused') ? <p className="text-[12.5px] text-[var(--ink)]">{move.error}</p> : null}
      <ErrorLine message={actionError} />
      {open ? (
        <div className="flex flex-wrap gap-2">
          {running && move.state === 'running' ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={() => void pause(move.id)}>
              <Pause className="h-4 w-4" aria-hidden="true" />
              Pause
            </button>
          ) : null}
          {move.state === 'paused' ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={() => void resume(move.id)}>
              <Play className="h-4 w-4" aria-hidden="true" />
              Resume
            </button>
          ) : null}
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void cancel(move.id)}>
            <X className="h-4 w-4" aria-hidden="true" />
            Cancel
          </button>
        </div>
      ) : null}
      <PanelSection title="Steps">
        <Steps move={move} />
      </PanelSection>
      <Differences move={move} />
      {report && (move.state === 'done' || move.state === 'cancelled') ? (
        <PanelSection title="Report">
          <Property icon={Folder} label="Copied">
            <span className="tabular-nums">
              {report.copiedFiles.toLocaleString('en-GB')} files · {formatBytes(report.copiedBytes)}
            </span>
          </Property>
          <Property icon={Check} label="Checked">
            {report.verified ? (report.verifyMode === 'checksum' ? 'every file, by its contents' : 'every file, by size and time') : 'not checked'}
          </Property>
          <Property icon={Clock} label="Took">
            <span className="tabular-nums">
              {Math.max(1, Math.round(report.seconds / 60))} min{report.averageRate > 0 ? ` · ${formatRate(report.averageRate)}` : ''}
            </span>
          </Property>
          <Property icon={HardDrive} label="Old copy">
            {report.noOldCopy
              ? 'Nothing was left behind.'
              : report.sourceReused
              ? `Its old copy is in use again since ${reusedSince(report.reusedAt)}.`
              : report.sourceRemoved
              ? `removed, ${formatBytes(report.freedBytes ?? 0)} free again on ${moveDiskName(move, move.sourceDisk)}`
              : report.removing
                ? 'removing…'
                : move.kind === 'copy-in'
                  ? `still on ${moveDiskName(move, move.sourceDisk)}, not changed`
                  : `still on ${moveDiskName(move, move.sourceDisk)}`}
          </Property>
          {report.rolledBack ? <PanelNote>The app did not come back healthy on the new place, so Yard put it back on its old files.</PanelNote> : null}
          {report.removeError ? <ErrorLine message={report.removeError} /> : null}
          {report.warnings.map((w) => (
            <PanelNote key={w}>{w}</PanelNote>
          ))}
        </PanelSection>
      ) : null}
      {canRemoveSource(move) ? (
        <>
          <button type="button" className={`${DANGER_BUTTON} self-start`} onClick={() => setRemoving(true)}>
            <Trash2 className="h-4 w-4" aria-hidden="true" />
            Remove the old copy…
          </button>
          {removing ? <RemoveOldCopyDialog move={move} onClose={() => setRemoving(false)} /> : null}
        </>
      ) : null}
      {move.state === 'cancelled' && report?.warnings.length === 0 ? <PanelNote>The original files were not touched.</PanelNote> : null}
    </div>
  );
}
