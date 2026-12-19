/**
 * @file RegistrySignIns.tsx
 * @description Private registry sign-ins: the ones Yard has, each with Test and Remove, and the form to add one. The password or token is write-only and sealed on the server; a saved one shows only as dots. A fine-grained GitHub token for ghcr.io gets a warning, because ghcr.io refuses those for pulls even though the sign-in test passes.
 * Used by: the Docker images page's Registries card and the wizard's apps step (private suite images).
 */
import { useEffect, useState, type FormEvent } from 'react';
import { Check, Trash2, X } from '@/icons/chrome';
import { useRegistriesStore } from '@/stores/registriesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { tokenAdvice } from '@/lib/registryToken';

function Verdict({ host }: { host: string }) {
  const result = useRegistriesStore((s) => s.tests[host]);
  if (!result) return null;
  if (result === 'pending') {
    return (
      <span role="status" className="text-[12.5px] text-[var(--ink-2)]">
        Testing…
      </span>
    );
  }
  return (
    <span role="status" className="inline-flex items-center gap-1 text-[12.5px] font-medium" style={{ color: result.ok ? 'var(--hue-green-ink)' : 'var(--hue-red-ink)' }}>
      {result.ok ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <X className="h-3.5 w-3.5" aria-hidden="true" />}
      {result.ok ? 'Sign-in works' : (result.message ?? 'Sign-in failed')}
    </span>
  );
}

/** The sign-ins with Test and Remove, and the form to add one. */
export function RegistrySignIns() {
  const registries = useRegistriesStore((s) => s.registries);
  const error = useRegistriesStore((s) => s.error);
  const [host, setHost] = useState('');
  const [username, setUsername] = useState('');
  const [secret, setSecret] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void useRegistriesStore.getState().load();
  }, []);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    const saved = await useRegistriesStore.getState().save({ host: host.trim(), username: username.trim(), secret });
    setSaving(false);
    if (saved) {
      setHost('');
      setUsername('');
      setSecret('');
      void useRegistriesStore.getState().test(saved);
    }
  };

  const advice = tokenAdvice(host, secret);

  return (
    <>
      <ErrorLine message={error} />
      {registries && registries.length > 0 ? (
        <ul aria-label="Registry sign-ins" className="flex flex-col divide-y divide-[var(--line)]">
          {registries.map((r) => (
            <li key={r.host} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-[13.5px]">
              <span className="min-w-0 flex-1">
                <span className="block break-all font-mono text-[13px] text-[var(--ink)]">{r.host}</span>
                <span className="block text-xs text-[var(--ink-2)]">
                  {r.username} · <span aria-label="Password hidden">{r.secret}</span>
                </span>
              </span>
              <Verdict host={r.host} />
              <button type="button" className={OUTLINE_BUTTON} onClick={() => void useRegistriesStore.getState().test(r.host)}>
                Test
              </button>
              <button type="button" aria-label={`Remove the sign-in for ${r.host}`} className={OUTLINE_BUTTON} onClick={() => void useRegistriesStore.getState().remove(r.host)}>
                <Trash2 className="h-4 w-4" aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      ) : registries ? (
        <p className="text-[13px] text-[var(--ink-2)]">No registry sign-ins yet. Public images need none.</p>
      ) : null}
      <form onSubmit={(event) => void submit(event)} aria-label="Add a registry" className="flex flex-col gap-3">
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]">
          <TextField label="Registry" placeholder="ghcr.io" value={host} onChange={(e) => setHost(e.target.value)} autoCapitalize="none" spellCheck={false} required help="As in the image name. Docker Hub is docker.io." />
          <TextField label="User name" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} required />
          <TextField label="Password or token" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} autoComplete="new-password" required help="An access token with read access is best." />
        </div>
        {advice ? (
          <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
            {advice}
          </p>
        ) : null}
        <div>
          <button type="submit" disabled={saving} className={CORAL_BUTTON}>
            {saving ? 'Saving…' : 'Save and test'}
          </button>
        </div>
      </form>
    </>
  );
}
