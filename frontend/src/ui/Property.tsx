/**
 * @file Property.tsx
 * @description The side panel's parts ("Side panel, as Drift's"): a section under a kicker, and the property row, a 40 px tile on paper-2 with a static coral icon, a quiet label and the value on the right.
 * Based on drift@62684fe:frontend/src/app/shell/panels/infoParts.tsx (`Property`); Yard passes an icon component from icons/chrome (the same line drawings) where Drift passes a line icon name.
 * Used by: App detail's side panel and any panel that lists properties.
 */
import type { ReactNode } from 'react';
import type { YardIcon } from '@/icons/chrome';
import { Kicker } from './Card';

export function PanelSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2" aria-label={title}>
      <Kicker as="h3">{title}</Kicker>
      <div className="flex flex-col gap-1.5">{children}</div>
    </section>
  );
}

export function Property({ icon: Icon, label, children, testId }: { icon: YardIcon; label: string; children: ReactNode; testId?: string }) {
  return (
    <div className="flex min-h-10 min-w-0 items-center gap-2.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-1.5 text-[13px]" data-testid={testId ?? `prop-${label.toLowerCase().replace(/\s+/g, '-')}`}>
      <Icon className="h-[18px] w-[18px] flex-shrink-0 text-[var(--coral)]" aria-hidden="true" />
      <span className="flex-shrink-0 text-[var(--ink-2)]">{label}</span>
      <span className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-x-2 gap-y-1 truncate text-right text-[var(--ink)]">{children}</span>
    </div>
  );
}

/** A quiet sentence under a panel section ("Yard checks the registry daily…"). */
export function PanelNote({ children }: { children: ReactNode }) {
  return <p className="text-[12.5px] leading-normal text-[var(--ink-2)]">{children}</p>;
}
