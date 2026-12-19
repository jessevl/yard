/**
 * @file MovesPage.tsx
 * @description The Moves page: every move as a plain row, running and past: what moves, from where to where, its state with an icon and a word, progress with its percentage and time left, and a Report link once it is done. A row opens the move's side panel (?open=<id>) with its steps, Pause, Resume and Cancel, the files a failed check listed and "Remove the old copy". It follows the `moves` topic while open. Moves start from a folder or an app's files on the Disks page.
 * Used by: the /storage/moves route.
 */
import { LineIcon } from '@/icons/LineIcon';
import { moveDiskName, moveStatus, moveWhat, progressText } from '@/lib/moveText';
import { useMoves } from '@/lib/useMoves';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useMovesStore } from '@/stores/movesStore';
import { Meter } from '@/ui/Meter';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { PanelContent } from '@frameer/shell/StageParts';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { MovePanel } from './MovePanel';

export function MovesPage() {
  const moves = useMoves();
  const error = useMovesStore((s) => s.error);
  const { id: selected, select } = useSelectedRow();
  const current = moves?.find((m) => m.id === selected) ?? null;
  return (
    <Page testId="moves-page">
      <PageHeader title="Moves" sub="Copies between disks run in the background and carry on if Yard restarts. Nothing is deleted until you remove the old copy yourself." />
      <ErrorLine message={error} />
      {!moves ? (
        <p className="text-[13px] text-[var(--ink-2)]">Reading the moves…</p>
      ) : moves.length === 0 ? (
        <EmptyState kind="folder" title="No moves yet">
          Open a folder or an app’s files on the Disks page and choose Move.
        </EmptyState>
      ) : (
        <Table columns="minmax(200px,2fr) minmax(150px,1fr) minmax(160px,1.2fr) 90px" headers={['Move', 'State', 'Progress', '']} label="Moves" minWidth={720} framed testId="moves-table">
          {moves.map((m) => (
            <Row key={m.id} selected={m.id === selected} onOpen={() => select(m.id)} testId={`move-${m.id}`}>
              <NameCell
                onOpen={() => select(m.id)}
                icon={<LineIcon name="move" size={18} className="flex-shrink-0" />}
                title={moveWhat(m)}
                meta={`${moveDiskName(m, m.sourceDisk)} → ${moveDiskName(m, m.destDisk)}`}
              />
              <Cell>
                <StatusChip status={moveStatus(m)} />
              </Cell>
              <Cell>
                {m.state === 'done' || m.state === 'cancelled' || m.state === 'failed' || m.state === 'planned' ? null : (
                  <span className="flex w-full min-w-0 flex-col gap-1">
                    <Meter percent={m.progress?.percent ?? 0} label={`${moveWhat(m)}, ${m.progress?.percent ?? 0} percent`} />
                    <span className="text-xs tabular-nums text-[var(--ink-2)]">{progressText(m) || 'Waiting'}</span>
                  </span>
                )}
              </Cell>
              <Cell>
                {m.state === 'done' ? (
                  <button type="button" className="rounded-sm text-[13px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => select(m.id)}>
                    Report
                  </button>
                ) : null}
              </Cell>
            </Row>
          ))}
        </Table>
      )}
      {current ? (
        <PanelContent title={moveWhat(current)}>
          <MovePanel move={current} />
        </PanelContent>
      ) : null}
    </Page>
  );
}
