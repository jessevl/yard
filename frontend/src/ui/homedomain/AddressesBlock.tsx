/**
 * @file AddressesBlock.tsx
 * @description The home domain end to end, for the Addresses page and the first-run step: before a domain, the offer; after, the plate with its stations. It reads the status (polling while Yard is working on a step), opens the three-question sheet to start, to replace the token or to change the name, asks before removing (the apps go back to their .local names), and shows the server's warnings. Only the owner edits; other admins see it read only.
 * Used by: AddressesPage, ReachStep.
 */
import { useEffect, useState } from 'react';
import { useAuthStore } from '@/stores/authStore';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { ErrorLine } from '@/ui/Page';
import { AddressOffer } from './AddressOffer';
import { AddressPlate } from './AddressPlate';
import { HomeSheet, type SheetStart } from './HomeSheet';
import { stillPending } from './homeDomainModel';

const POLL_MS = 4000;

export function AddressesBlock() {
  const { status, providers, error, warning } = useHomeDomainStore();
  const yardHost = useNetworkStore((s) => s.yardHost);
  const isOwner = useAuthStore((s) => s.me?.owner === true);
  const [sheet, setSheet] = useState<SheetStart | null>(null);
  const [removing, setRemoving] = useState(false);

  useEffect(() => {
    const store = useHomeDomainStore.getState();
    void store.refresh();
    if (isOwner) void store.loadProviders();
  }, [isOwner]);

  const waiting = status ? stillPending(status) : false;
  useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => void useHomeDomainStore.getState().refresh(), POLL_MS);
    return () => clearInterval(timer);
  }, [waiting]);

  // The route editor and the trust card read their flags from the network status.
  const flags = status ? `${status.hideHomeHttp}${status.hideCATrust}${status.domain}` : '';
  useEffect(() => {
    if (flags) void useNetworkStore.getState().load();
  }, [flags]);

  if (!status && !error) return <p className="text-[13px] text-[var(--ink-2)]">Reading your addresses…</p>;
  const configured = Boolean(status?.configured);
  return (
    <div className="flex flex-col gap-3">
      {configured && status ? (
        <AddressPlate
          status={status}
          isOwner={isOwner}
          onCheck={() => useHomeDomainStore.getState().check()}
          onToken={() => setSheet(1)}
          onName={() => setSheet(2)}
          onRemove={() => setRemoving(true)}
        />
      ) : (
        <AddressOffer yardName={yardHost} isOwner={isOwner} onStart={() => setSheet(0)} />
      )}
      <ErrorLine message={error ?? (status?.error && !configured ? status.error : null)} />
      {warning ? (
        <p role="status" className="text-[13px] text-[var(--ink-2)]">
          {warning}
        </p>
      ) : null}
      {sheet !== null && isOwner && providers ? <HomeSheet providers={providers} existing={status?.configured ? status : null} start={sheet} onClose={() => setSheet(null)} /> : null}
      {removing ? (
        <ConfirmDialog title={`Remove ${status?.domain ?? 'the home domain'}?`} actionLabel="Remove domain" onConfirm={() => useHomeDomainStore.getState().remove()} onClose={() => setRemoving(false)}>
          <p className="text-[13.5px] text-[var(--ink)]">
            Your apps go back to their .local names, and the certificate for {status?.domain} is no longer kept up. Yard also tries to delete the address record it wrote at your DNS provider and
            forgets the saved credentials. Nothing in your apps is deleted.
          </p>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}
