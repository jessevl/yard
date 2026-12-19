/**
 * @file PackageTable.tsx
 * @description The pending apt updates, in two groups, Security first and then Regular: each group has its header (a dot and a word, the count, the archive it comes from) and a row per package with its name, the version now → new in mono and "needs a restart" when the restart reasons name it. A long group shows its first rows and "Show N more". Packages that `dist-upgrade` would remove are listed under the table. Docker is held back and has its own card.
 * Used by: the Host updates page.
 */
import { useState } from 'react';
import type { HostPackage } from '@/api';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { groupOrigin, groupPackages } from './hostUpdatesText';

const SHOWN = 5;
const ROW = 'grid min-h-11 max-md:gap-y-0.5 grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_130px] items-center gap-3 border-t border-[var(--line)] px-[18px] py-1.5 text-[13.5px] max-md:grid-cols-[minmax(0,1fr)_auto]';

function Versions({ pkg }: { pkg: HostPackage }) {
  return (
    <span className="min-w-0 truncate font-mono text-xs text-[var(--ink-2)] max-md:col-span-2 max-md:order-last max-md:whitespace-normal max-md:break-all">
      {pkg.old ? (
        <>
          {pkg.old} <span aria-label="to">→</span>{' '}
        </>
      ) : (
        <>new · </>
      )}
      <span className="text-[var(--ink)]">{pkg.new}</span>
    </span>
  );
}

function Group({ tone, title, packages, restartFor }: { tone: 'warn' | 'quiet'; title: string; packages: readonly HostPackage[]; restartFor: ReadonlySet<string> }) {
  const [all, setAll] = useState(false);
  if (packages.length === 0) return null;
  const shown = all ? packages : packages.slice(0, SHOWN);
  const origin = groupOrigin(packages);
  return (
    <div role="group" aria-label={`${title} updates`}>
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 border-t border-[var(--line)] bg-[var(--paper-2)] px-[18px] py-3 first:border-t-0">
        <StatusWord tone={tone}>{title}</StatusWord>
        <b className="whitespace-nowrap text-[13.5px] font-[650] text-[var(--ink)]">
          {packages.length} {packages.length === 1 ? 'package' : 'packages'}
        </b>
        <span className="flex-1 max-md:hidden" />
        {origin ? <span className="min-w-0 text-xs text-[var(--ink-2)] max-md:basis-full max-md:break-words">{origin}</span> : null}
      </div>
      {shown.map((pkg) => (
        <div key={`${pkg.name}:${pkg.arch}`} className={ROW}>
          <b className="min-w-0 truncate font-mono text-[12.5px] font-[550] text-[var(--ink)]">{pkg.name}</b>
          <Versions pkg={pkg} />
          <span className="text-right text-xs text-[var(--ink-2)]">{restartFor.has(pkg.name) ? 'needs a restart' : ''}</span>
        </div>
      ))}
      {packages.length > SHOWN ? (
        <div className="border-t border-[var(--line)] px-[18px] py-2.5">
          <button type="button" aria-expanded={all} onClick={() => setAll(!all)} className="rounded-md text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
            {all ? 'Show fewer' : `Show ${packages.length - SHOWN} more`}
          </button>
        </div>
      ) : null}
    </div>
  );
}

export function PackageTable({ packages, removals, restartReasons }: { packages: readonly HostPackage[]; removals: readonly string[]; restartReasons: readonly string[] }) {
  const { security, regular } = groupPackages(packages);
  const restartFor = new Set(restartReasons);
  return (
    <div className="flex flex-col gap-2">
      <section aria-label="Pending updates" data-testid="host-packages" className="overflow-hidden rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)]">
        <Group tone="warn" title="Security" packages={security} restartFor={restartFor} />
        <Group tone="quiet" title="Regular" packages={regular} restartFor={restartFor} />
      </section>
      {removals.length > 0 ? (
        <p className="text-[12.5px] text-[var(--ink-2)]" data-testid="host-removals">
          These updates also remove: <span className="font-mono">{removals.join(', ')}</span>.
        </p>
      ) : null}
    </div>
  );
}
