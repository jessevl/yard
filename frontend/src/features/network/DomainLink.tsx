/**
 * @file DomainLink.tsx
 * @description The secondary line under a route's domain name: an "Open" link to the domain name and the `.local` name next to it in grey (left out while .local names are off).
 * Used by: RouteRows.
 */
import { ExternalLink } from '@/icons/chrome';

export function DomainLink({ domain, local }: { domain: string; local?: string }) {
  return (
    <span className="flex flex-wrap items-center gap-x-2 text-[12px] font-normal text-[var(--ink-2)]">
      <a
        href={`https://${domain}`}
        target="_blank"
        rel="noreferrer"
        aria-label={`Open ${domain}`}
        className="inline-flex items-center gap-1 rounded-sm text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        Open
        <ExternalLink className="h-3 w-3" aria-hidden="true" />
      </a>
      {local ? <span data-testid="local-name">{local}</span> : null}
    </span>
  );
}
