/**
 * @file CompassUpdates.tsx
 * @description Compass's version and updates, from Frameer's settings kit: the version that runs with the newest release the last check found and when that was (or why it failed), Check now, Update (coral, the one action), the release notes and the space its models take; and the danger zone's Remove, opening in place with the switch that also deletes the models. An image built on this server says it is never checked.
 * Used by: CompassPage.
 */
import { useState } from 'react';
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import { DangerConfirm, DangerRow, DangerZone, Group, Row, StatusRow } from '@frameer/settings';
import type { CompassInsight, CompassStatus } from '@/api';
import { formatBytes, formatWhen } from '@/lib/format';
import { CORAL_BUTTON } from '@/ui/controls';

interface Props {
  status: CompassStatus;
  insight: CompassInsight | null;
  busy: boolean;
  checking: boolean;
  onCheck: () => void;
  onUpdate: () => void;
}

/** What the last check says. Only one that worked and found nothing is "Up to date". */
function checkWord(u: CompassInsight['update'] | undefined, latest: string | undefined): { tone: StatusTone; word: string } {
  if (u?.local) return { tone: 'quiet', word: 'Not checked' };
  if (latest) return { tone: 'warn', word: `${latest} is out` };
  if (u?.problem) return { tone: 'warn', word: 'Could not check' };
  if (u && !u.checkedAt) return { tone: 'quiet', word: 'Not checked yet' };
  return { tone: 'ok', word: 'Up to date' };
}

export function CompassUpdates({ status, insight, busy, checking, onCheck, onUpdate }: Props) {
  const u = insight?.update;
  const latest = status.update ?? u?.latest;
  const notes = u?.notes;
  const { tone, word } = checkWord(u, latest);
  const checked = `Last checked ${u?.checkedAt ? formatWhen(u.checkedAt) : 'not yet'}`;
  return (
    <Group title="Version and updates" foot="Yard looks for a new release once a day. Updating keeps the models; backups leave the models and the cache out: they can be downloaded again." testId="compass-version">
      <StatusRow
        line="upload"
        label={`Compass ${insight?.version ?? status.version}`}
        hint={u?.local ? 'Built on this server: not checked' : u?.problem ? `${u.problem} ${checked}` : checked}
        tone={tone}
        status={word}
        action={status.on && !u?.local ? (checking ? 'Checking…' : 'Check now') : undefined}
        actionBusy={busy || !!status.job}
        onAction={onCheck}
      />
      {status.update ? (
        <Row
          line="download"
          label={`Update to ${status.update}`}
          hint="The models stay."
          control={
            <button type="button" className={CORAL_BUTTON} disabled={busy || !!status.job} onClick={onUpdate}>
              Update to {status.update}
            </button>
          }
        />
      ) : null}
      {notes ? <Row line="file" label="Release notes" href={notes} external /> : null}
      <Row line="drive" label="Models and cache" value={`${formatBytes(status.disk.models)} · ${formatBytes(status.disk.cache)}`} />
    </Group>
  );
}

/** The danger zone's row: Remove Compass, opening in place to what goes and the switch that also deletes the models. */
export function CompassRemove({ status, busy, onRemove }: { status: CompassStatus; busy: boolean; onRemove: (models: boolean) => Promise<string | null | void> }) {
  const [models, setModels] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const go = async () => {
    setRemoving(true);
    setProblem(null);
    try {
      const refused = await onRemove(models);
      if (refused) setProblem(refused);
    } catch (reason) {
      setProblem(reason instanceof Error ? reason.message : 'Yard could not remove Compass.');
    } finally {
      setRemoving(false);
    }
  };
  return (
    <DangerZone testId="compass-danger">
      <DangerRow line="trash" label="Remove Compass" hint="The apps lose their AI features." testId="row-compass-remove">
        <DangerConfirm consequence="The apps lose their AI features and Compass stops. Your apps and their data stay as they are." confirmLabel="Remove" busyLabel="Removing…" busy={removing || busy || !!status.job} onConfirm={() => void go()}>
          <label className="flex items-start gap-2 text-[13px] text-[var(--ink)]">
            <input type="checkbox" className="mt-0.5 h-4 w-4 accent-[var(--coral-strong)]" checked={models} onChange={(e) => setModels(e.target.checked)} />
            <span>
              Also delete the downloaded models ({formatBytes(status.disk.models + status.disk.cache)})
              <span className="block text-[12.5px] text-[var(--ink-2)]">Turning Compass on again downloads them again.</span>
            </span>
          </label>
          {problem ? (
            <p role="alert" className="text-[12.5px] text-[var(--hue-red-ink)]">
              {problem}
            </p>
          ) : null}
        </DangerConfirm>
      </DangerRow>
    </DangerZone>
  );
}
