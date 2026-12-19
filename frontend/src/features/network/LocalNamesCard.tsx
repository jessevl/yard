/**
 * @file LocalNamesCard.tsx
 * @description The .local names beneath the addresses: "Local names" while no home domain is set or the names are off, "Without internet" once a domain is set and they are on, with "Trust on a device" for Yard's own certificate authority. With a home domain set it also holds the switch that stops Yard announcing the .local names: the apps are then opened at their home domain names only, so the card says so and offers no certificate trust (those steps are for .local names). Turning it off asks first, because the names stop working on the home network. Beneath it sits the switch that counts this network's IPv6 addresses as home.
 * Used by: AddressesPage.
 */
import { useEffect, useState } from 'react';
import { requestErrorMessage } from '@/api';
import { Home, Monitor } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { SwitchRow } from './fields';
import { TrustCard } from './TrustCard';

export function LocalNames({ withDomain }: { withDomain: boolean }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirmOff, setConfirmOff] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const domain = useHomeDomainStore((s) => (s.status?.configured ? s.status.domain : ''));
  const loaded = useNetworkStore((s) => s.loaded);
  const announced = useNetworkStore((s) => s.status?.localNames !== false);
  // Removing the home domain turns the names back on on the server; read the status again.
  useEffect(() => {
    void useNetworkStore.getState().load();
  }, [withDomain]);
  const off = withDomain && loaded && !announced;
  const ipv6Home = useNetworkStore((s) => s.status?.ipv6Home !== false);

  const change = async (on: boolean): Promise<string | null> => {
    setBusy(true);
    setError(null);
    try {
      await useNetworkStore.getState().saveLocalNames(on);
      return null;
    } catch (reason) {
      const problem = requestErrorMessage(reason, 'Yard could not save this setting.');
      setError(problem);
      return problem;
    } finally {
      setBusy(false);
    }
  };

  const changeIPv6 = async (on: boolean) => {
    setBusy(true);
    setError(null);
    try {
      await useNetworkStore.getState().saveIPv6Home(on);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save this setting.'));
    } finally {
      setBusy(false);
    }
  };

  const row = off
    ? `Yard does not announce .local names for your apps. Open them at their ${domain ? `<name>.${domain}` : 'home domain'} addresses.`
    : withDomain
      ? 'At home, the .local names keep working, also when the internet is down.'
      : 'Names ending in .local work at home only.';
  // "Without internet" is what the .local names are for once a domain is set; with them off the card is about the names themselves.
  const title = withDomain && !off ? 'Without internet' : 'Local names';
  return (
    <section aria-label={title} className="flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4" data-testid="local-names">
      <div className="flex flex-wrap items-center gap-3">
        <span aria-hidden="true" className="grid h-10 w-10 flex-shrink-0 place-items-center rounded-[12px] bg-[var(--paper-2)] text-[var(--ink-2)]">
          {withDomain && !off ? <LineIcon name="wifioff" size={20} /> : <Home className="h-5 w-5" />}
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[15px] font-[650] text-[var(--ink)]">{title}</h3>
          <p className="text-[13px] text-[var(--ink-2)]" data-testid="local-names-row">
            {row}
          </p>
        </div>
        {off ? null : (
          <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className={OUTLINE_BUTTON}>
            <Monitor className="h-3.5 w-3.5" aria-hidden="true" />
            Trust on a device
          </button>
        )}
      </div>
      {withDomain && loaded ? (
        <>
          <SwitchRow
            label="Announce .local names"
            description={off ? 'Off. Turn it on to make your apps answer at their .local names again.' : 'On. Turn it off once every device uses your domain.'}
            checked={announced}
            disabled={busy}
            onChange={(on) => (on ? void change(true) : setConfirmOff(true))}
          />
          <ErrorLine message={error} />
        </>
      ) : null}
      {loaded ? (
        <>
          <SwitchRow
            label="Count this network's IPv6 addresses as home"
            description={ipv6Home ? 'On. Devices at home that use IPv6 skip the sign-in steps meant for the internet. Turn it off on a network shared with strangers.' : 'Off. Only the private IPv4 addresses count as home; IPv6 devices sign in like the internet does.'}
            checked={ipv6Home}
            disabled={busy}
            onChange={(on) => void changeIPv6(on)}
          />
          {withDomain ? null : <ErrorLine message={error} />}
        </>
      ) : null}
      {open && !off ? <TrustCard bare /> : null}
      {confirmOff ? (
        <ConfirmDialog title="Turn off .local names?" actionLabel="Turn off .local names" onConfirm={() => change(false)} onClose={() => setConfirmOff(false)}>
          <p className="text-[13.5px] text-[var(--ink)]">The .local names stop working on your home network. Your apps stay at their addresses on {domain}.</p>
          <p className="mt-2 text-[13px] text-[var(--ink-2)]">Those addresses are looked up over the internet, so during an outage your apps may not open by name.</p>
          <p className="mt-2 text-[13px] text-[var(--ink-2)]">Anything that still opens an app by its .local name, like a bookmark or an installed web app, needs the new address. You can turn the names back on here at any time.</p>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}
