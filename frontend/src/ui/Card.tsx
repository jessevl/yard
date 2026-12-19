/**
 * @file Card.tsx
 * @description The content card: paper, a hairline, an 18 px radius and 16 px padding; its header is a 15 px title, a quiet meta line and an optional link at the end in coral ink. Also the stat tile: a kicker with a quiet aside, one big number with its unit, a sparkline or meter, and one quiet line.
 * Used by: the Overview, App detail, Alerts, Activity, Resources and Docker screens.
 */
import type { ReactNode } from 'react';
import { AppLink } from '@frameer/shell/AppLink';

export const CARD = 'flex min-w-0 flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4';

/** `bare` drops the frame, for a card shown inside a disclosure of another card. */
export function Card({ children, className = '', label, bare = false }: { children: ReactNode; className?: string; label?: string; bare?: boolean }) {
  return (
    <section aria-label={label} className={`${bare ? 'flex min-w-0 flex-col gap-3' : CARD} ${className}`}>
      {children}
    </section>
  );
}

export function CardHeader({ title, meta, link, id }: { title: string; meta?: ReactNode; link?: { href: string; label: string }; id?: string }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5">
      <h2 id={id} className="text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">
        {title}
      </h2>
      {meta ? <span className="min-w-0 truncate text-[12.5px] text-[var(--ink-2)] max-[480px]:order-last max-[480px]:basis-full max-[480px]:whitespace-normal">{meta}</span> : null}
      <span className="flex-1" />
      {link ? (
        <AppLink href={link.href} className="flex-shrink-0 rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
          {link.label}
        </AppLink>
      ) : null}
    </div>
  );
}

/** The 11 px uppercase label over a tile or a panel section. */
export function Kicker({ children, as: Tag = 'span' }: { children: ReactNode; as?: 'span' | 'h3' }) {
  return <Tag className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{children}</Tag>;
}

interface StatTileProps {
  kicker: string;
  /** The quiet text at the end of the kicker row ("52 °C", "16 GB"). */
  aside?: ReactNode;
  /** The big number, or several (Network shows ↓ and ↑). */
  value: ReactNode;
  children?: ReactNode;
  /** The one quiet line under the meter or sparkline. */
  note?: ReactNode;
  /** Phones show the tiles 2×2, smaller. */
  compact?: boolean;
  testId?: string;
}

export function StatTile({ kicker, aside, value, children, note, compact = false, testId }: StatTileProps) {
  return (
    <section aria-label={kicker} data-testid={testId} className={`flex min-w-0 flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] ${compact ? 'gap-1.5 p-3' : 'gap-2 p-4'}`}>
      <div className="flex h-[18px] min-w-0 items-center gap-2.5">
        <Kicker>{kicker}</Kicker>
        <span className="flex-1" />
        {aside ? <span className="truncate text-[12.5px] tabular-nums text-[var(--ink-2)]">{aside}</span> : null}
      </div>
      <div className={`flex min-w-0 flex-wrap items-baseline gap-x-[18px] font-[650] tabular-nums tracking-[-0.02em] text-[var(--ink)] ${compact ? 'text-[22px] leading-7' : 'text-[26px] leading-[30px]'}`}>{value}</div>
      {children}
      {note ? <div className="min-w-0 text-[12.5px] text-[var(--ink-2)]">{note}</div> : null}
    </section>
  );
}

/** A big number with its unit in the small quiet style ("18" "%"). */
export function Big({ value, unit, prefix }: { value: string; unit?: string; prefix?: string }) {
  return (
    <span className="whitespace-nowrap">
      {prefix ? <span className="mr-0.5 text-lg font-normal text-[var(--ink-2)]">{prefix}</span> : null}
      {value}
      {unit ? <small className="ml-[3px] text-sm font-medium tracking-normal text-[var(--ink-2)]">{unit}</small> : null}
    </span>
  );
}
