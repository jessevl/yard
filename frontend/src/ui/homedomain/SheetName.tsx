/**
 * @file SheetName.tsx
 * @description Question 3 of the sheet: the sub-name (only that is typed), the app addresses it gives, and three lines on what becomes visible and what is shared before "Turn on": the record shows in public DNS but points at a home address; one certificate from Let's Encrypt; and only this box is shared with the tailnet.
 * Used by: HomeSheet.
 */
import { Globe, Lock, Shield } from '@/icons/chrome';
import type { PreviewApp } from './sheetModel';

const SHOWN = 6;

export function SheetName({ sub, onSub, apex, apps, valid }: { sub: string; onSub: (value: string) => void; apex: string; apps: PreviewApp[]; valid: boolean }) {
  const full = `${sub.trim().toLowerCase() || 'home'}.${apex}`;
  return (
    <div className="flex flex-col gap-4">
      <div>
        <label htmlFor="sheet-sub" className="text-[12.5px] font-[550] text-[var(--ink)]">
          Name for your apps
        </label>
        <div className={`mt-1.5 flex items-center overflow-hidden rounded-xl border bg-[var(--paper)] pr-3 focus-within:border-[var(--coral)] focus-within:ring-2 focus-within:ring-[var(--coral-line)] ${valid ? 'border-[var(--line-2)]' : 'border-[var(--hue-red-stroke)]'}`}>
          <input id="sheet-sub" data-autofocus value={sub} onChange={(e) => onSub(e.target.value)} autoCapitalize="none" spellCheck={false} autoComplete="off" aria-label="Sub-name" className="h-9 min-w-0 flex-1 bg-transparent px-3 font-mono text-[13.5px] text-[var(--ink)] focus-visible:outline-none" />
          <span className="flex-shrink-0 font-mono text-[13px] text-[var(--ink-2)]">.{apex}</span>
        </div>
        <p className="mt-1.5 text-[12.5px] text-[var(--ink-2)]">A sub-name leaves {apex}’s own records alone.</p>
      </div>
      {apps.length > 0 ? (
        <div>
          <p className="mb-1.5 text-[12.5px] text-[var(--ink-2)]">Your apps will open at</p>
          <ul className="grid gap-1.5 [grid-template-columns:repeat(auto-fill,minmax(min(100%,210px),1fr))]" aria-label="App addresses">
            {apps.slice(0, SHOWN).map((a) => (
              <li key={a.prefix} className="min-w-0 rounded-xl bg-[var(--paper-2)] px-3 py-2">
                <span className="block break-words font-mono text-[12px] text-[var(--ink)]">{a.prefix}.{full}</span>
                <span className="block break-words font-mono text-[11.5px] text-[var(--ink-2)]">{a.local}</span>
              </li>
            ))}
          </ul>
          {apps.length > SHOWN ? <p className="mt-1 text-[12.5px] text-[var(--ink-2)]">and {apps.length - SHOWN} more</p> : null}
        </div>
      ) : null}
      <ul className="flex flex-col gap-2.5 rounded-2xl bg-[var(--paper-2)] p-3.5 text-[13px] text-[var(--ink)]" aria-label="What this does">
        <li className="flex items-start gap-2.5">
          <Globe className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <span>
            Yard publishes <code className="font-mono text-[12.5px]">*.{full}</code> with a home address. It shows in public DNS, but nothing outside your home can reach it.
          </span>
        </li>
        <li className="flex items-start gap-2.5">
          <Lock className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <span>Then gets one certificate from Let’s Encrypt.</span>
        </li>
        <li className="flex items-start gap-2.5">
          <Shield className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <span>And shares only this box with your tailnet (not your network), so the names work away.</span>
        </li>
      </ul>
    </div>
  );
}
