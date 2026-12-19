/**
 * @file dockerParts.tsx
 * @description Small parts the Docker lists and panels share: links to an app or to another Docker row (`/docker/<kind>?open=…`, so the panel opens there), a quiet tag, and the box that says why something cannot be removed.
 * Used by: the Docker lists and the four panels.
 */
import type { ReactNode } from 'react';
import { PanelNote } from '@/ui/Property';
import { AppLink } from '@frameer/shell/AppLink';

export const LINK = 'rounded-sm text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

export function AppLinks({ slugs }: { slugs: readonly string[] }) {
  if (slugs.length === 0) return <span className="text-[var(--ink-2)]">—</span>;
  return (
    <span className="flex min-w-0 flex-wrap gap-x-2">
      {slugs.map((slug) => (
        <AppLink key={slug} href={`/apps/${slug}`} className={LINK}>
          {slug}
        </AppLink>
      ))}
    </span>
  );
}

/** A link that opens another Docker row's panel. */
export function DockerLink({ kind, to, children }: { kind: 'containers' | 'images' | 'volumes' | 'networks'; to: string; children: ReactNode }) {
  return (
    <AppLink href={`/docker/${kind}?open=${encodeURIComponent(to)}`} className={`${LINK} truncate`}>
      {children}
    </AppLink>
  );
}

export function Tag({ children }: { children: string }) {
  return <span className="inline-flex h-6 items-center whitespace-nowrap rounded-full bg-[var(--paper-3)] px-[9px] text-xs font-medium text-[var(--ink-2)]">{children}</span>;
}

/** Why a row cannot be removed, in the server's words, in the panel. */
export function BlockedNote({ blocked }: { blocked?: string }) {
  return blocked ? <PanelNote>{blocked}</PanelNote> : null;
}
