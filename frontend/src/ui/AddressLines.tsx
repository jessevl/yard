/**
 * @file AddressLines.tsx
 * @description The two addresses of a share under its name in the list: what to type on Windows and what to type on a Mac, each with its own copy button, so neither has to be looked for in a menu.
 * Used by: the Shares screens and the restore panel's finished line.
 */
import { useState } from 'react';
import { Check, Copy } from '@/icons/chrome';
import { readable } from '@/ui/addressText';

function Line({ label, value, share, deep }: { label: string; value: string; share: string; deep: boolean }) {
  const [copied, setCopied] = useState(false);
  const copy = () => {
    void navigator.clipboard?.writeText(value).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="w-[52px] flex-shrink-0 text-[11.5px] text-[var(--ink-2)]">{label}</span>
      <code className="min-w-0 font-mono text-[11.5px] text-[var(--ink-2)] [overflow-wrap:anywhere]" title={readable(value)}>
        {/* Break after a slash only, never inside "Time Machine"; a path below a share (deep) also breaks after a backslash. */}
        {readable(value).split(deep ? /(?<=[/\\])/ : /(?<=\/)/).map((part, i, all) => (
          <span key={i} className="whitespace-nowrap">
            {part}
            {i < all.length - 1 || deep ? <wbr /> : null}
          </span>
        ))}
      </code>
      <button
        type="button"
        onClick={copy}
        aria-label={`Copy the ${label} address of ${share}`}
        className="grid h-6 w-6 flex-shrink-0 place-items-center rounded-full text-[var(--ink-2)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        {copied ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
      </button>
    </span>
  );
}

/** `deep`: the addresses lead to a folder below the share, so they are long and may break after any slash. */
export function AddressLines({ name, windows, mac, deep = false }: { name: string; windows: string; mac: string; deep?: boolean }) {
  if (!windows && !mac) return null;
  return (
    <span className="mt-0.5 flex min-w-0 flex-col text-xs font-normal">
      {windows ? <Line label="Windows" value={windows} share={name} deep={deep} /> : null}
      {mac ? <Line label="Mac" value={mac} share={name} deep={deep} /> : null}
    </span>
  );
}
