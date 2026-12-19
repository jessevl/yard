/**
 * @file Avatars.tsx
 * @description The overlapping initials of the people who can open a share (the "Who" column), each in the person's own hue. The hue rule is the one People uses (a hue from the login name, so the same person is the same color everywhere); features never import each other, so it is repeated here. The names are also written out for screen readers.
 * Used by: SharesPage and the share panel.
 */
import type { CSSProperties } from 'react';
import { hueOf } from '@/lib/hue';

export function Avatar({ name, size = 26 }: { name: string; size?: number }) {
  const hue = hueOf(name);
  const style = { width: size, height: size, fontSize: size * 0.42, background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` } as CSSProperties;
  return (
    <span aria-hidden="true" className="grid flex-shrink-0 place-items-center rounded-full font-[650] ring-2 ring-[var(--paper)]" style={style}>
      {name.slice(0, 1).toUpperCase()}
    </span>
  );
}

/** Up to four tiles stacked, then "+n". */
export function AvatarStack({ names, summary, empty }: { names: readonly string[]; summary: string; empty: string }) {
  if (names.length === 0) return <span className="text-xs text-[var(--ink-2)]">{empty}</span>;
  const shown = names.slice(0, 4);
  return (
    <span className="flex items-center" title={summary}>
      <span className="sr-only">{summary}</span>
      {shown.map((name, i) => (
        <span key={name} className={i ? '-ml-1.5' : ''}>
          <Avatar name={name} />
        </span>
      ))}
      {names.length > shown.length ? <span aria-hidden="true" className="ml-1.5 text-xs text-[var(--ink-2)]">+{names.length - shown.length}</span> : null}
    </span>
  );
}
