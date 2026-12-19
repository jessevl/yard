/**
 * @file DestinationCheckStep.tsx
 * @description The Check step of Add a destination: the test of the destination as a status word with Facts (what it is, where, how it is encrypted). Yard tests the connection when the person presses Add and stores nothing if the test fails, so before that the word says what is still missing or that the test runs on Add, while it runs "Testing the connection", and after a failure it says so with the storage's own answer. Off-site kinds also say the recovery key is needed to read them.
 * Used by: DestinationDialog.
 */
import { ErrorLine } from '@/ui/Page';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { StatusWord, type StatusTone } from '@frameer/components/ui/StatusWord';
import { isOffsite } from '@/lib/backupText';
import { destinationAddress, KIND_LABEL, type DestinationDraft } from './destinationForm';

interface Props {
  draft: DestinationDraft;
  /** What is missing before it can be added, from destinationProblem; null when it can. */
  problem: string | null;
  busy: boolean;
  /** The storage's answer to a failed test. */
  error: string | null;
  /** The name of the chosen USB disk, when there is one. */
  diskName: string;
}

export function DestinationCheckStep({ draft, problem, busy, error, diskName }: Props) {
  const word: { tone: StatusTone; text: string } = busy
    ? { tone: 'quiet', text: 'Testing the connection…' }
    : error
      ? { tone: 'bad', text: 'Could not connect. Nothing was added.' }
      : problem
        ? { tone: 'quiet', text: 'Not ready yet' }
        : { tone: 'quiet', text: 'Not tested yet. Yard tests the connection when you press Add.' };
  const offsite = isOffsite(draft.kind);
  const hasOwnPassword = draft.repoPassword !== '';
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px]" role="status">
        <StatusWord tone={word.tone}>{word.text}</StatusWord>
      </p>
      {problem && !busy && !error ? <p className="text-[12.5px] text-[var(--ink-2)]">{problem}</p> : null}
      <Facts>
        <Fact label="Kind">{KIND_LABEL[draft.kind]}</Fact>
        <Fact label="Where">
          <span className="break-all">{destinationAddress(draft, diskName) || 'Not set yet'}</span>
        </Fact>
        <Fact label="Encryption">{hasOwnPassword ? 'Its own repository password' : 'Yard’s recovery key'}</Fact>
        {draft.kind === 'usb' && draft.diskSerial ? <Fact label="Folder on the disk">{draft.subdir || 'yard-backup'}</Fact> : null}
      </Facts>
      {offsite ? <p className="text-[12.5px] text-[var(--ink-2)]">These backups are encrypted and kept off-site. The recovery key is needed to read them on another server.</p> : null}
      <ErrorLine message={error} />
    </div>
  );
}
