/**
 * @file SheetDomain.tsx
 * @description Question 1 of the sheet: the domain. Typing it asks the server which provider hosts its DNS (from the name servers); a found one shows as "DNS at <provider>" with "Not right?", an unknown one (or a server without the lookup) shows the provider tiles to pick from. Twelve providers work; the guided six come first.
 * Used by: HomeSheet.
 */
import { useMemo, useState } from 'react';
import type { HomeProvider } from '@/api';
import { Loader2 } from '@/icons/chrome';
import { TextField } from '@/ui/fields';
import { splitProviders } from './homeDomainModel';
import { Monogram, ProviderTile } from './ProviderTiles';

interface Props {
  domain: string;
  onDomain: (value: string) => void;
  providers: HomeProvider[];
  providerId: string;
  onProvider: (id: string) => void;
  /** The provider the name servers point to, "" when unknown, null while asking or for a server without the lookup. */
  detected: string | null;
  asking: boolean;
  valid: boolean;
}

export function SheetDomain({ domain, onDomain, providers, providerId, onProvider, detected, asking, valid }: Props) {
  const { guided, more } = useMemo(() => splitProviders(providers), [providers]);
  const [choosing, setChoosing] = useState(false);
  const found = detected ? providers.find((p) => p.id === detected) : undefined;
  const picked = providers.find((p) => p.id === providerId);
  const showFound = Boolean(found) && picked?.id === found?.id && !choosing;
  const showPicker = valid && !asking && !showFound && (choosing || detected !== null || providerId === '');
  const grid = 'grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(160px,1fr))]';
  const tile = (p: HomeProvider) => <ProviderTile key={p.id} provider={p} selected={p.id === providerId} onPick={() => { onProvider(p.id); setChoosing(false); }} />;
  return (
    <div className="flex flex-col gap-4">
      <TextField
        label="Your domain"
        placeholder="example.com"
        autoCapitalize="none"
        spellCheck={false}
        autoComplete="off"
        data-autofocus
        value={domain}
        onChange={(e) => onDomain(e.target.value)}
        className="font-mono"
      />
      {valid && asking ? (
        <p role="status" className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          Finding where {domain.trim()} keeps its DNS…
        </p>
      ) : null}
      {showFound && found ? (
        <div className="flex items-center gap-3 rounded-2xl bg-[var(--paper-2)] p-3" data-testid="provider-found">
          <Monogram id={found.id} label={found.label} />
          <div className="min-w-0 flex-1">
            <b className="text-[14px] font-semibold text-[var(--ink)]">DNS at {found.label}</b>
            <p className="text-[12.5px] text-[var(--ink-2)]">Found from {domain.trim()}’s name servers</p>
          </div>
          <button type="button" onClick={() => setChoosing(true)} className="rounded-md px-2 text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
            Not right?
          </button>
        </div>
      ) : null}
      {showPicker ? (
        <div className="flex flex-col gap-2">
          <p className="text-[13px] text-[var(--ink)]">{choosing ? 'Where is its DNS?' : detected === '' ? 'Yard does not know these name servers. Where is its DNS?' : 'Where is its DNS?'}</p>
          <div className={grid}>{guided.map(tile)}</div>
          {more.length > 0 ? (
            <details open={more.some((p) => p.id === providerId)} className="text-[13px] text-[var(--ink-2)]">
              <summary className="cursor-pointer text-[var(--ink)]">More providers</summary>
              <div className={`${grid} mt-2`}>{more.map(tile)}</div>
            </details>
          ) : null}
        </div>
      ) : null}
      <p className="text-[12.5px] text-[var(--ink-2)]">Works with Infomaniak, Cloudflare, deSEC, Hetzner, OVH, TransIP and six more. No domain? deSEC and DuckDNS are free.</p>
    </div>
  );
}
