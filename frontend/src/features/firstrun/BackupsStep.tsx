/**
 * @file BackupsStep.tsx
 * @description Wizard step 5: backups, optional. It asks the backups client for the recovery key, shows it with the server's warning, and records that the person saved it (`confirmRecoveryKey`) before marking the step done. A button opens the restore from a settings backup (RestoreFromBackup). When the server has no key to show (the client answers null) the step points to the Backups page and stays skippable. The step never shows a made-up key.
 * Used by: SetupWizard.
 */
import { useEffect, useState } from 'react';
import { Link } from '@tanstack/react-router';
import { backupsClient, requestErrorMessage, type RecoveryKey } from '@/api';
import { useWizardStore } from '@/stores/wizardStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { FormError } from '@frameer/shell/AuthShell';
import { RestoreFromBackup } from './RestoreFromBackup';
import { StepActions, StepFrame } from './StepFrame';

export function BackupsStep({ onDone, onSkip }: { onDone: () => void; onSkip: () => void }) {
  const mark = useWizardStore((s) => s.mark);
  const [key, setKey] = useState<RecoveryKey | null | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const [restoring, setRestoring] = useState(false);

  useEffect(() => {
    let live = true;
    backupsClient()
      .recoveryKey()
      .then((value) => live && setKey(value))
      .catch((reason: unknown) => {
        if (!live) return;
        setKey(null);
        setError(requestErrorMessage(reason, 'Yard could not read the recovery key.'));
      });
    return () => {
      live = false;
    };
  }, []);

  const save = async () => {
    try {
      await backupsClient().confirmRecoveryKey();
      await mark('backups', 'done');
      onDone();
    } catch (reason: unknown) {
      setError(requestErrorMessage(reason, 'Yard could not record that the key is saved.'));
    }
  };

  if (restoring) return <RestoreFromBackup onBack={() => setRestoring(false)} />;

  if (key === undefined) {
    return (
      <StepFrame title="Backups" intro="Backups protect your files and Yard's settings.">
        <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
          Checking…
        </p>
      </StepFrame>
    );
  }

  if (key === null) {
    return (
      <StepFrame title="Backups" intro="Backups protect your files and Yard's settings.">
        <FormError message={error} />
        <p className="max-w-[560px] text-[13.5px] text-[var(--ink)]" data-testid="backups-later">
          There is no recovery key to show yet. Nothing here needs doing now: you can set up backups on the{' '}
          <Link to="/backups" className="text-[var(--coral-ink)] underline">
            Backups page
          </Link>
          .
        </p>
        <div className="pt-1">
          <button type="button" className={OUTLINE_BUTTON} onClick={() => setRestoring(true)}>
            Restore from a Yard settings backup
          </button>
        </div>
        <StepActions onSkip={onSkip} onContinue={onSkip} continueLabel="Continue" />
      </StepFrame>
    );
  }

  return (
    <StepFrame title="Backups" intro="This recovery key unlocks your backups and Yard's sealed settings if this server is lost. Keep it somewhere safe, away from this server.">
      <FormError message={error} />
      <div className="flex max-w-[560px] flex-col gap-2 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] p-4">
        <b className="text-sm font-[550] text-[var(--ink)]">Recovery key</b>
        <code className="break-all font-mono text-[13px] text-[var(--ink)]" data-testid="recovery-key">
          {key.key}
        </code>
        {key.warning ? <p className="text-[13px] text-[var(--ink-2)]">{key.warning}</p> : null}
      </div>
      <div className="pt-1">
        <button type="button" className={OUTLINE_BUTTON} onClick={() => setRestoring(true)}>
          Restore from a Yard settings backup
        </button>
      </div>
      <StepActions onSkip={onSkip} onContinue={() => void save()} continueLabel="I saved it" />
    </StepFrame>
  );
}
