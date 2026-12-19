/**
 * @file ProviderTiles.tsx
 * @description The provider picker's tiles: each DNS provider's monogram in its own brand colour (drawn here, no logo files) and a selectable tile. Used when the domain's provider cannot be found from its name servers, or when the person says the found one is not right.
 * Used by: SheetDomain.
 */
import type { CSSProperties } from 'react';
import type { HomeProvider } from '@/api';
import { Check } from '@/icons/chrome';

/** Each provider's monogram in its own brand colour (drawn here, no logo files). */
const BRAND: Record<string, { mark: string; bg: string; fg: string }> = {
  infomaniak: { mark: 'IK', bg: '#0098FF', fg: '#FFFFFF' },
  cloudflare: { mark: 'CF', bg: '#F6821F', fg: '#1A1A1A' },
  desec: { mark: 'dS', bg: '#1F6F5C', fg: '#FFFFFF' },
  hetzner: { mark: 'HZ', bg: '#D50C2D', fg: '#FFFFFF' },
  ovh: { mark: 'OVH', bg: '#000E9C', fg: '#FFFFFF' },
  transip: { mark: 'TI', bg: '#0D6EBD', fg: '#FFFFFF' },
  gandi: { mark: 'Ga', bg: '#6640D2', fg: '#FFFFFF' },
  porkbun: { mark: 'PB', bg: '#EF7878', fg: '#1A1A1A' },
  netcup: { mark: 'NC', bg: '#2B4C7E', fg: '#FFFFFF' },
  ionos: { mark: 'IO', bg: '#003D8F', fg: '#FFFFFF' },
  duckdns: { mark: 'DD', bg: '#F5C518', fg: '#1A1A1A' },
  route53: { mark: 'R53', bg: '#8C4FFF', fg: '#FFFFFF' },
};

export function Monogram({ id, label }: { id: string; label: string }) {
  const b = BRAND[id] ?? { mark: label.slice(0, 2).toUpperCase(), bg: '#6B6B6B', fg: '#FFFFFF' };
  const style = { background: b.bg, color: b.fg } as CSSProperties;
  return (
    <span aria-hidden="true" className="grid h-8 w-8 flex-shrink-0 place-items-center rounded-[10px] text-[11px] font-bold tracking-tight" style={style}>
      {b.mark}
    </span>
  );
}

export function ProviderTile({ provider, selected, onPick }: { provider: HomeProvider; selected: boolean; onPick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={selected}
      onClick={onPick}
      className={`flex h-[52px] min-w-0 items-center gap-2.5 rounded-2xl border px-3 text-left text-[13.5px] font-medium text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${selected ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)] hover:bg-[var(--paper-2)]'}`}
    >
      <Monogram id={provider.id} label={provider.label} />
      <span className="truncate">{provider.label}</span>
      {selected ? <Check className="ml-auto h-4 w-4 flex-shrink-0 text-[var(--coral-ink)]" aria-hidden="true" /> : null}
    </button>
  );
}
