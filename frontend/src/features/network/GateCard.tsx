/**
 * @file GateCard.tsx
 * @description "Sign in from the internet": the switch (off by default) and the public sign-in name, e.g. signin.example.net. While it is on, people open a suite app on its public name, sign in on this name with their password and two-step code, and only get the apps they have under People. Yard itself stays at home. The card lists what the name answers; everything else is a 404. Only the owner changes it; other admins see it read-only (the server checks again).
 * Used by: DomainsTab.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useNetworkStore } from '@/stores/networkStore';
import { Card, CardHeader } from '@/ui/Card';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { Field, SwitchRow } from './fields';

export function GateCard({ bare = false }: { bare?: boolean } = {}) {
  const gate = useNetworkStore((s) => s.gate);
  const isOwner = useAuthStore((s) => s.me?.owner === true);
  const [host, setHost] = useState(gate?.host ?? '');
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirmOff, setConfirmOff] = useState(false);

  if (!gate) return null;

  const save = async (enabled: boolean) => {
    setSaving(true);
    setSaved(false);
    setError(null);
    try {
      await useNetworkStore.getState().saveGate({ enabled, host: host.trim().toLowerCase() });
      setSaved(true);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save this setting.'));
    } finally {
      setSaving(false);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    void save(gate.enabled);
  };

  return (
    <Card label="Sign in from the internet" bare={bare}>
      <CardHeader title="Sign in from the internet" meta={gate.enabled ? 'On' : 'Off'} />
      <p className="text-[13px] text-[var(--ink-2)]">
        People you gave an app sign in on one name with a password and two-step code; Yard itself stays at home.
      </p>
      <form onSubmit={submit} aria-label="Sign-in name settings" className="flex flex-col gap-3">
        <Field
          label="Sign-in name"
          placeholder="signin.example.net"
          autoCapitalize="none"
          spellCheck={false}
          help="A name on your own domain, pointing at your home."
          value={host}
          disabled={!isOwner}
          onChange={setHost}
        />
        <SwitchRow
          label="Sign in from the internet"
          description={gate.enabled ? `On at ${gate.url}.` : 'Off. Enter the name first.'}
          checked={gate.enabled}
          disabled={!isOwner || saving || (!gate.enabled && host.trim() === '')}
          onChange={(on) => (!on && gate.publicRoutes.length > 0 ? setConfirmOff(true) : void save(on))}
        />
        <ErrorLine message={error} />
        {isOwner ? null : <p className="text-[13px] text-[var(--ink-2)]">Only the owner can change this.</p>}
        <div className={isOwner ? 'flex flex-wrap items-center gap-2' : 'hidden'}>
          <button type="submit" disabled={saving || host.trim() === '' || host.trim().toLowerCase() === gate.host} className={CORAL_BUTTON}>
            {saving ? 'Saving…' : 'Save name'}
          </button>
          {saved ? (
            <span role="status" className="text-[13px] text-[var(--ink-2)]">
              Saved.
            </span>
          ) : null}
        </div>
      </form>
      <details className="text-[13px] text-[var(--ink-2)]">
        <summary className="cursor-pointer text-[var(--ink)]">What this name answers</summary>
        <ul className="mt-2 flex flex-col gap-0.5 font-mono text-xs" data-testid="gate-paths">
          {gate.paths.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        <p className="mt-2">Everything else answers “not found”; two-step and password changes happen at home.</p>
      </details>
      {confirmOff ? (
        <ConfirmDialog title="Turn off Sign in from the internet?" actionLabel="Turn it off" onConfirm={() => save(false)} onClose={() => setConfirmOff(false)}>
          <p className="text-[13.5px] text-[var(--ink)]">These names get locked from the internet until it is on again. Nobody gets in, and nothing is left unguarded:</p>
          <ul className="mt-2 flex flex-col gap-0.5 font-mono text-[13px] text-[var(--ink)]" data-testid="gate-dependents">
            {gate.publicRoutes.map((host) => (
              <li key={host}>{host}</li>
            ))}
          </ul>
        </ConfirmDialog>
      ) : null}
    </Card>
  );
}
