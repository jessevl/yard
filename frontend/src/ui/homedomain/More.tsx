/**
 * @file More.tsx
 * @description A collapsible section that keeps a page scannable: a real details element with a keyboard-focusable summary.
 * Used by: AddressOffer and the Network and first-run screens.
 */
import type { ReactNode } from 'react';

export function More({ title, children, open = false }: { title: string; children: ReactNode; open?: boolean }) {
  return (
    <details open={open} className="text-[13px] text-[var(--ink-2)]">
      <summary className="cursor-pointer rounded-md font-medium text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">{title}</summary>
      <div className="mt-2.5 flex flex-col gap-2">{children}</div>
    </details>
  );
}
