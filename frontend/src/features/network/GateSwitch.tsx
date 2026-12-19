/**
 * @file GateSwitch.tsx
 * @description "Turn on Sign in from the internet", from where a suite app needs it: one button, with the sign-in name asked first when none is saved yet. Only the owner can turn it on; others are told so. The full settings live in the gate row of From the internet.
 * Used by: OpenSheet.
 */
import { useState } from 'react';
import { requestErrorMessage } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { Field } from './fields';

export function GateSwitch({ owner }: { owner: boolean }) {
  const gate = useNetworkStore((s) => s.gate);
  const [host, setHost] = useState(gate?.host ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  if (!owner) return <p className="text-[12.5px] text-[var(--ink-2)]">Sign in from the internet is off. Only the owner can turn it on.</p>;
  const turnOn = async () => {
    setBusy(true);
    setError(null);
    try {
      await useNetworkStore.getState().saveGate({ enabled: true, host: host.trim().toLowerCase() });
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not turn it on.'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-2">
      <p className="text-[12.5px] text-[var(--ink-2)]">Sign in from the internet is off.</p>
      <Field label="Sign-in name" placeholder="signin.example.net" autoCapitalize="none" spellCheck={false} value={host} onChange={setHost} help="A name on your own domain, pointing at your home." />
      <ErrorLine message={error} />
      <div>
        <button type="button" disabled={busy || host.trim() === ''} onClick={() => void turnOn()} className={OUTLINE_BUTTON}>
          {busy ? 'Turning on…' : 'Turn on'}
        </button>
      </div>
    </div>
  );
}
