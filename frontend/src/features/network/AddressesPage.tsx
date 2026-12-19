/**
 * @file AddressesPage.tsx
 * @description Addresses: what you type to open Yard and your apps. The home domain comes first (the offer, the three-question sheet, then the stations and cards), and the .local names stay beneath as the fallback: "Local names" while no domain is set, "Without internet" once one is, each with "Trust on a device" for Yard's own certificate authority. With a domain set, the switch for announcing the .local names lives on the lower card.
 * Used by: NetworkPage.
 */
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { AddressesBlock } from '@/ui/homedomain/AddressesBlock';
import { LocalNames } from './LocalNamesCard';

export function AddressesPage() {
  const configured = useHomeDomainStore((s) => s.status?.configured === true);
  return (
    <div className="flex max-w-[860px] flex-col gap-3">
      <AddressesBlock />
      <LocalNames withDomain={configured} />
    </div>
  );
}
