/**
 * @file PublicIpRow.tsx
 * @description "Your public address: <ip> · via Tailscale / lookup / fixed": the address the public names point at, with Change. The dialog sets the lookup address (an https address that answers with the address as plain text; empty is the default) or a fixed address, and "Look it up now" learns it again. A failed lookup keeps the last good address and says why.
 * Used by: InternetPage.
 */
import { useState } from 'react';
import { requestErrorMessage, type PublicIp } from '@/api';
import { useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { Field } from './fields';

const VIA: Record<string, string> = { tailscale: 'via Tailscale', lookup: 'via lookup', manual: 'fixed' };

function ChangeDialog({ ip, onClose }: { ip: PublicIp; onClose: () => void }) {
  const [fixed, setFixed] = useState(ip.manual);
  const [lookup, setLookup] = useState(ip.lookupUrl === ip.defaultLookupUrl ? '' : ip.lookupUrl);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await action();
      return true;
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save this.'));
      return false;
    } finally {
      setBusy(false);
    }
  };
  const save = async () => {
    if (await run(() => useNetworkStore.getState().savePublicIp({ manual: fixed.trim(), lookupUrl: lookup.trim() }))) onClose();
  };
  return (
    <Dialog
      title="Your public address"
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy} onClick={() => void save()}>
            {busy ? 'Saving…' : 'Save'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p className="text-[13px] text-[var(--ink-2)]">Yard learns it from Tailscale while it runs, else from one lookup. Type a fixed address if your provider gives you one.</p>
        <Field label="Fixed address" placeholder="203.0.113.9" autoCapitalize="none" spellCheck={false} value={fixed} onChange={setFixed} help="Leave empty to learn it." />
        <Field label="Lookup address" placeholder={ip.defaultLookupUrl} autoCapitalize="none" spellCheck={false} value={lookup} onChange={setLookup} help="An https address that answers with your address as plain text. Empty is the default." />
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}

export function PublicIpRow() {
  const ip = useNetworkStore((s) => s.publicIp);
  const [changing, setChanging] = useState(false);
  const [looking, setLooking] = useState(false);
  if (!ip) return null;
  const look = async () => {
    setLooking(true);
    await useNetworkStore.getState().loadPublicIp(true);
    setLooking(false);
  };
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-1 text-[13px] text-[var(--ink-2)]" data-testid="public-ip">
      <p className="min-w-0 flex-1">
        Your public address:{' '}
        <b className="font-mono font-[550] text-[var(--ink)]">{ip.address || 'not known yet'}</b>
        {ip.address && ip.source ? ` · ${VIA[ip.source] ?? ip.source}` : ''}
        {ip.error ? <span style={{ color: 'var(--hue-red-ink)' }}> · {ip.error}</span> : null}
      </p>
      <button type="button" className={OUTLINE_BUTTON} disabled={looking} onClick={() => void look()}>
        {looking ? 'Looking…' : 'Look it up now'}
      </button>
      <button type="button" className={OUTLINE_BUTTON} onClick={() => setChanging(true)}>
        Change
      </button>
      {changing ? <ChangeDialog ip={ip} onClose={() => setChanging(false)} /> : null}
    </div>
  );
}
