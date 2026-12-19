/**
 * @file DestinationsPage.tsx
 * @description Destinations (pane entry "Destinations"): every place backups are kept, with whether it can be reached, what is stored, the last integrity check and how many backups write to it. A destination opens in the side panel (?open=<id>) with Test, Check now, Change, Restore from here and Remove; "Add destination" starts the destination dialog.
 * Used by: the /backups/destinations route.
 */
import { useEffect, useState } from 'react';
import type { Destination } from '@/api';
import { Plus } from '@/icons/chrome';
import { checkText, reachStatus } from '@/lib/backupText';
import { formatBytes } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useTopic } from '@/lib/useTopic';
import { PanelContent } from '@frameer/shell/StageParts';
import { useBackupsStore, type BackupEvent } from '@/stores/backupsStore';
import { Card } from '@/ui/Card';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { RowMenu } from '@/ui/RowMenu';
import { StatusChip } from '@/ui/StatusChip';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { DeleteDestinationDialog } from './DeleteDestinationDialog';
import { DESTINATION_ICON } from './destinationKinds';
import { DestinationPanel } from './DestinationPanel';
import { useBackupDialogs } from './useBackupDialogs';

export function DestinationsPage() {
  const overview = useBackupsStore((s) => s.overview);
  const error = useBackupsStore((s) => s.error);
  const { id: open, select, clear } = useSelectedRow();
  const [removing, setRemoving] = useState<Destination | null>(null);

  useEffect(() => {
    void useBackupsStore.getState().load();
  }, []);
  useTopic<BackupEvent>('backups', (event) => useBackupsStore.getState().applyEvent(event));

  const destinations = overview?.destinations ?? [];
  const jobs = overview?.jobs ?? [];
  const dialogs = useBackupDialogs(destinations);
  const current = destinations.find((d) => d.id === open);

  return (
    <Page testId="destinations-page">
      <PageHeader
        title="Destinations"
        sub={overview ? `${destinations.length} ${destinations.length === 1 ? 'destination' : 'destinations'}` : 'Reading the destinations…'}
        actions={
          <button type="button" className={CORAL_BUTTON} onClick={dialogs.newDestination}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            Add destination
          </button>
        }
      />
      <ErrorLine message={error} />
      {overview && destinations.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">No destination yet. Choose where backups go: a USB disk, a folder, S3-compatible storage, an SFTP server or Azure Blob Storage.</p> : null}
      {destinations.length > 0 ? (
        <Card label="Destinations" className="gap-0 py-1">
          <Table columns="minmax(160px,1.2fr) 140px minmax(110px,0.8fr) minmax(0,1.4fr) 90px 44px" headers={['Destination', 'Reach', 'Stored', 'Integrity check', 'Backups', '']} label="Destinations" minWidth={700}>
            {destinations.map((d) => {
              const Icon = DESTINATION_ICON[d.kind];
              return (
                <Row key={d.id} selected={open === d.id} onOpen={() => select(d.id)} testId={`destination-${d.id}`}>
                  <NameCell icon={<Icon className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />} title={d.name} meta={d.address} onOpen={() => select(d.id)} />
                  <Cell>
                    <StatusChip status={reachStatus(d)} />
                  </Cell>
                  <Cell>{d.usage ? `${formatBytes(d.usage.bytes)} · ${d.usage.snapshots}` : 'Nothing yet'}</Cell>
                  <Cell className="truncate text-[var(--ink-2)]">{checkText(d)}</Cell>
                  <Cell>{jobs.filter((job) => job.destinations.includes(d.id)).length}</Cell>
                  <Cell>
                    <RowMenu
                      label={`${d.name} actions`}
                      items={[
                        { label: 'Open', onSelect: () => select(d.id) },
                        { label: 'Check now', onSelect: () => void dialogs.check(d), disabled: !d.available },
                        { label: 'Change', onSelect: () => dialogs.editDestination(d) },
                        { label: 'Remove…', danger: true, onSelect: () => setRemoving(d) },
                      ]}
                    />
                  </Cell>
                </Row>
              );
            })}
          </Table>
        </Card>
      ) : null}

      {current ? (
        <PanelContent title={current.name}>
          <DestinationPanel key={current.id} destination={current} jobs={jobs} onEdit={() => dialogs.editDestination(current)} onCheck={() => void dialogs.check(current)} onGone={clear} />
        </PanelContent>
      ) : null}
      {removing ? <DeleteDestinationDialog destination={removing} jobs={jobs} onClose={() => setRemoving(null)} onDeleted={() => (open === removing.id ? clear() : undefined)} /> : null}
      {dialogs.dialogs}
    </Page>
  );
}
