/**
 * @file ManualRecord.tsx
 * @description The DNS record to type by hand when the provider's API cannot write it: name, type and value, with a copy button on the value.
 * Used by: Stations.
 */
import type { HomeDomainStatus } from '@/api';
import { Copy } from '@/icons/chrome';

export function ManualRecord({ record, domain }: { record: NonNullable<HomeDomainStatus['record']['manual']>; domain: string }) {
  const copy = () => void navigator.clipboard?.writeText(record.value).catch(() => undefined);
  return (
    <div className="mt-1.5 flex flex-col gap-1.5 rounded-2xl bg-[var(--paper)] p-3" data-testid="manual-record" aria-label={`The record to type for ${domain}`}>
      <p className="text-[12.5px] text-[var(--ink)]">Type this record in your provider’s DNS settings:</p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 font-mono text-xs text-[var(--ink)]">
        <dt className="text-[var(--ink-2)]">Name</dt>
        <dd className="break-all">{record.name}</dd>
        <dt className="text-[var(--ink-2)]">Type</dt>
        <dd>{record.type}</dd>
        <dt className="text-[var(--ink-2)]">Value</dt>
        <dd className="flex items-center gap-1.5 break-all">
          {record.value}
          <button
            type="button"
            aria-label="Copy the value"
            onClick={copy}
            className="rounded-md p-0.5 text-[var(--ink-2)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
          >
            <Copy className="h-3.5 w-3.5" />
          </button>
        </dd>
      </dl>
    </div>
  );
}
