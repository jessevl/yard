/**
 * @file HistoryTab.tsx
 * @description App detail's History tab: every update and rollback of the app, newest first, with what changed per service (only the services whose image changed; the rest folded), how it ended (a hue, an icon and a word), whether every container was healthy, who started it and when, and "Roll back" where the old images are still on the machine. Rolling back asks first; see RollbackDialog.
 * Used by: AppDetailPage.
 */
import { useEffect, useState } from 'react';
import type { App, HistoryRun } from '@/api';
import { RotateCcw } from '@/icons/chrome';
import { formatDateTime, parseTime } from '@/lib/format';
import { useAuthStore } from '@/stores/authStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { Card } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, Row, Table } from '@/ui/Table';
import { RollbackDialog } from './RollbackDialog';
import { actorText, changeLines, kindText, outcomeOf, runStatus } from './updateText';

/** What the run changed, per service: "redis 8-bookworm: a newer build", "server v1.131.2 → v1.131.3"; services that stayed the same are folded into one line. */
function Changes({ run }: { run: HistoryRun }) {
  const { changed, unchanged } = changeLines(run);
  if (changed.length === 0 && unchanged === 0) return <span className="text-[12.5px] text-[var(--ink-2)]">—</span>;
  return (
    <ul className="flex min-w-0 flex-col gap-0.5 text-[12.5px] text-[var(--ink-2)]">
      {changed.map((c) => (
        <li key={c.service} className="break-words">
          <span className="font-medium text-[var(--ink)]">{c.service}</span> {c.sameTag ? `${c.to}: ${run.kind === 'rollback' ? 'back to the earlier build' : 'a newer build'}` : `${c.from} → ${c.to}`}
        </li>
      ))}
      {unchanged > 0 ? <li>{changed.length ? 'and ' : ''}{unchanged} unchanged</li> : null}
    </ul>
  );
}

export function HistoryTab({ app }: { app: App }) {
  const runs = useUpdatesStore((s) => s.history[app.slug]);
  const error = useUpdatesStore((s) => s.historyError[app.slug]);
  const meId = useAuthStore((s) => s.me?.id);
  const [rolling, setRolling] = useState<HistoryRun | null>(null);
  useEffect(() => {
    void useUpdatesStore.getState().loadHistory(app.slug);
  }, [app.slug]);

  if (!runs) {
    return error ? <ErrorLine message={error} /> : <EmptyState kind="recent" size="compact">Reading the history…</EmptyState>;
  }
  if (runs.length === 0) {
    return (
      <EmptyState kind="recent" title="Nothing has changed yet">
        Updates and rollbacks of {app.name} will be listed here, with the images before and after, so you can go back to an earlier state.
      </EmptyState>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      <ErrorLine message={error} />
      <Card label="History" className="gap-0 overflow-hidden p-0">
        <Table label="History" columns="130px minmax(0,2fr) 150px 70px 120px 110px" headers={['When', 'What changed', 'Result', 'Healthy', 'Started by', '']} minWidth={760} testId="history-table">
          {runs.map((run) => {
            const outcome = outcomeOf(run.result);
            return (
              <Row key={run.id} testId={`history-${run.id}`}>
                <Cell>
                  <span className="flex flex-col">
                    <span className="text-[13px] font-medium text-[var(--ink)]">{kindText(run)}</span>
                    <time className="text-[12px] text-[var(--ink-2)]" dateTime={parseTime(run.created).toISOString()}>
                      {formatDateTime(run.created)}
                    </time>
                  </span>
                </Cell>
                <Cell>
                  <Changes run={run} />
                </Cell>
                <Cell>
                  <span title={outcome.detail}>
                    <StatusChip status={runStatus(run.result)} />
                  </span>
                </Cell>
                <Cell>{run.healthy ? 'Yes' : 'No'}</Cell>
                <Cell className="truncate text-[12.5px]">{actorText(run.createdBy, meId)}</Cell>
                <Cell>
                  {run.canRollback ? (
                    <button type="button" className={`${OUTLINE_BUTTON} h-7 px-2.5`} aria-label={`Roll back to the images before the ${kindText(run).toLowerCase()} of ${formatDateTime(run.created)}`} onClick={() => setRolling(run)}>
                      <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
                      Roll back
                    </button>
                  ) : (
                    <span className="text-[12px] text-[var(--ink-2)]" title="The run changed nothing, or its images are no longer on this machine">
                      —
                    </span>
                  )}
                </Cell>
              </Row>
            );
          })}
        </Table>
      </Card>
      <p className="text-[12.5px] text-[var(--ink-2)]">A rollback goes back to the images of that run. When Yard made a backup before the update, you can restore the data from it too.</p>
      {rolling ? <RollbackDialog slug={app.slug} name={app.name} run={rolling} onClose={() => setRolling(null)} /> : null}
    </div>
  );
}
