/**
 * @file AcmeCard.tsx
 * @description "Certificates for your own domain": where certificates for your own domain come from (Let's Encrypt by default, proven over port 80; the authority is shown by name with its address as detail, the default restorable; ports 80 and 443 must be forwarded and no DNS-provider account is needed).
 * Used by: DomainsTab, under its "Certificates" disclosure.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { Card, CardHeader } from '@/ui/Card';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { acmeAuthorityName } from './acmeAuthority';
import { Field } from './fields';

export function AcmeCard({ bare = false }: { bare?: boolean } = {}) {
  const acme = useNetworkStore((s) => s.status?.acme);
  const [directory, setDirectory] = useState(acme?.default ? '' : (acme?.directory ?? ''));
  const [email, setEmail] = useState(acme?.email ?? '');
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const save = async (next: { directory: string; email: string }) => {
    setSaving(true);
    setSaved(false);
    setError(null);
    try {
      await useNetworkStore.getState().saveAcme(next);
      setSaved(true);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save the certificate settings.'));
    } finally {
      setSaving(false);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    void save({ directory: directory.trim(), email: email.trim() });
  };

  return (
    <Card label="Certificates for your own domain" bare={bare}>
      <CardHeader title="Certificates for your own domain" meta="ACME" />
      <p className="text-[13px] text-[var(--ink-2)]">
        Let’s Encrypt, or the authority you set below; ports 80 and 443 must reach this box.
      </p>
      <p className="text-[13px] text-[var(--ink)]" data-testid="acme-current">
        Current authority: <span className="font-[550]">{acme ? acmeAuthorityName(acme.directory) : 'unknown'}</span>
        {acme?.default ? <span className="text-[var(--ink-2)]"> (the default)</span> : null}
        {acme ? <span className="mt-0.5 block break-all font-mono text-xs text-[var(--ink-2)]">{acme.directory}</span> : null}
      </p>
      <form onSubmit={submit} aria-label="Certificate authority" className="flex flex-col gap-3">
        <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(260px,1fr))]">
          <Field label="Authority address" type="url" placeholder="Leave empty for the default" autoCapitalize="none" spellCheck={false} help="An https:// ACME directory URL." value={directory} onChange={setDirectory} />
          <Field label="E-mail address" type="email" help="Where the authority can reach you about your certificates. Optional." value={email} onChange={setEmail} />
        </div>
        <ErrorLine message={error} />
        <div className="flex flex-wrap items-center gap-2">
          <button type="submit" disabled={saving} className={CORAL_BUTTON}>
            {saving ? 'Saving…' : 'Save'}
          </button>
          <button
            type="button"
            disabled={saving || acme?.default === true}
            onClick={() => {
              setDirectory('');
              void save({ directory: '', email: email.trim() });
            }}
            className={OUTLINE_BUTTON}
          >
            Use the default
          </button>
          {saved ? (
            <span role="status" className="text-[13px] text-[var(--ink-2)]">
              Saved.
            </span>
          ) : null}
        </div>
      </form>
    </Card>
  );
}
