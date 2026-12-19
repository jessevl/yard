/**
 * @file DestinationDialog.tsx
 * @description Add or change a destination as three steps under a plain big title: Where (the kind as choice cards, and for a disk the disks Yard knows), Details (the fields of that kind) and Check (the test and how the backups are encrypted). The connection is tested when the person presses Add; nothing is stored if the test fails, and the storage's own answer is shown. Add stays off until the form is valid. Keys and passwords are write-only: a saved one shows as "saved" and an empty field keeps it.
 * Used by: the Backups page.
 */
import { useEffect, useState, type FormEvent } from 'react';
import type { Destination } from '@/api';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { Step, Steps, type StepState } from '@frameer/components/ui/Steps';
import { DestinationCheckStep } from './DestinationCheckStep';
import { DestinationDetailsStep } from './DestinationDetailsStep';
import { DestinationWhereStep } from './DestinationWhereStep';
import { destinationInput, destinationProblem, draftOfDestination, emptyDestination, type DestinationDraft } from './destinationForm';

const FORM_ID = 'destination-form';

export function DestinationDialog({ destination, onClose }: { destination?: Destination; onClose: () => void }) {
  const editing = Boolean(destination);
  const [draft, setDraft] = useState<DestinationDraft>(() => (destination ? draftOfDestination(destination) : emptyDestination()));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const disks = useBackupsStore((s) => s.disks);
  const mapDisks = useStorageMapStore((s) => s.map?.disks);
  const set = <K extends keyof DestinationDraft>(key: K, value: DestinationDraft[K]) => {
    setError(null);
    setDraft((d) => ({ ...d, [key]: value }));
  };

  useEffect(() => {
    void useBackupsStore.getState().loadDisks();
  }, []);

  const problem = destinationProblem(draft, editing);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError(null);
    const failure = await useBackupsStore.getState().saveDestination(destinationInput(draft, editing), destination?.id);
    setBusy(false);
    if (failure) setError(failure);
    else onClose();
  };

  const diskName = mapDisks?.find((d) => d.serial === draft.diskSerial)?.name ?? draft.diskLabel;
  const hasWhere = draft.kind !== 'usb' || draft.diskSerial !== '';
  const hasDetails = !problem;
  const state = (done: boolean, ready: boolean): StepState => (done ? 'done' : ready ? 'current' : 'todo');

  return (
    <Dialog
      title={editing ? `Change ${destination?.name}` : 'Add a destination'}
      onClose={onClose}
      size="xl"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form={FORM_ID} disabled={busy || problem !== null} className={CORAL_BUTTON}>
            {busy ? 'Testing the connection…' : editing ? 'Save' : 'Add'}
          </button>
        </>
      }
    >
      <form id={FORM_ID} onSubmit={(event) => void submit(event)} aria-label="Destination" className="flex flex-col gap-4">
        <p className="text-[13px] text-[var(--ink-2)]">Yard tests the connection when you press {editing ? 'Save' : 'Add'}. Nothing is stored if the test fails.</p>
        <Steps label="Destination steps">
          <Step state={state(hasWhere, true)} title="Where">
            <DestinationWhereStep
              kind={draft.kind}
              editing={editing}
              diskSerial={draft.diskSerial}
              backupDisks={disks}
              onKind={(kind) => {
                setError(null);
                setDraft((d) => ({ ...emptyDestination(kind), name: d.name }));
              }}
              onDisk={(serial, label) => {
                setError(null);
                setDraft((d) => ({ ...d, diskSerial: serial, diskLabel: label }));
              }}
            />
          </Step>
          <Step state={state(hasDetails, hasWhere)} title="Details">
            <DestinationDetailsStep draft={draft} editing={editing} hasSecret={destination?.hasCredentials ?? false} set={set} />
          </Step>
          <Step state={state(false, hasWhere && hasDetails)} title="Check">
            <DestinationCheckStep draft={draft} problem={problem} busy={busy} error={error} diskName={diskName} />
          </Step>
        </Steps>
      </form>
    </Dialog>
  );
}
