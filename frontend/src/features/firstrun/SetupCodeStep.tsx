/**
 * @file SetupCodeStep.tsx
 * @description Wizard, before the account: the one-time setup code. It proves the person setting Yard up can see the server's own output, so nobody else on the network claims a fresh box first. The code is in the install output and in `docker logs yard`.
 * Used by: SetupWizard.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, startSetup, type SetupStart } from '@/api';
import { FormError } from '@frameer/shell/AuthShell';
import { Field, Submit } from '@/ui/AuthFields';

export function SetupCodeStep({ onStarted }: { onStarted: (start: SetupStart) => void }) {
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      onStarted(await startSetup(code.trim()));
    } catch (err) {
      setError(requestErrorMessage(err, 'Yard did not answer. Check that the server is running, then try again.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={(event) => void submit(event)} className="flex flex-col gap-[18px]" aria-labelledby="setup-title">
      <div>
        <h1 id="setup-title" className="text-2xl font-bold tracking-[-0.02em] text-[var(--ink)]">
          Prove it’s your server
        </h1>
        <p className="mt-1 text-[13.5px] text-[var(--ink-2)]">Yard printed a one-time setup code when it started. Only someone who can see the server’s output has it.</p>
      </div>
      <FormError message={error} />
      <div className="max-w-[460px]">
        <Field
          label="Setup code"
          value={code}
          onChange={(e) => setCode(e.target.value.toUpperCase())}
          autoComplete="off"
          autoCapitalize="characters"
          autoCorrect="off"
          spellCheck={false}
          className="font-mono tracking-[0.06em]"
          required
          autoFocus
          help={
            <>
              Letters and numbers in groups of four. It is in the output of the install script. It is also in Yard’s log on the server.
            </>
          }
        />
      </div>
      <div className="flex justify-end">
        <Submit busy={busy} busyLabel="Checking…">
          Continue
        </Submit>
      </div>
    </form>
  );
}
