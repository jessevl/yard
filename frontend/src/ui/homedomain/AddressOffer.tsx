/**
 * @file AddressOffer.tsx
 * @description Addresses before a domain is set: what the person has today (the .local name, which works at home only and needs trusting once on each device) beside the one recommended offer (the same address at home and away, a real certificate, nothing opened on the router, .local kept as the fallback) and a "Use my domain" button. "How it works" is three short lines. Only the owner can start.
 * Used by: AddressesBlock.
 */
import { Check, Globe, Home } from '@/icons/chrome';
import { CORAL_BUTTON } from '@/ui/controls';
import { StatusChip } from '@/ui/StatusChip';
import { More } from './More';

const FACTS = ['The same address at home and away (with Tailscale)', 'A real certificate: nothing to install on any device', 'Nothing opens on your router. .local keeps working as the fallback'];

export function AddressOffer({ yardName, isOwner, onStart }: { yardName: string; isOwner: boolean; onStart: () => void }) {
  const prefix = yardName.replace(/\.local$/, '') || 'drift';
  return (
    <div className="flex flex-col gap-3">
      <section aria-label="Today" className="flex flex-col gap-2.5 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
        <div className="flex items-center gap-3">
          <span aria-hidden="true" className="grid h-10 w-10 flex-shrink-0 place-items-center rounded-[12px] bg-[var(--paper-2)] text-[var(--ink-2)]">
            <Home className="h-5 w-5" />
          </span>
          <div className="min-w-0 flex-1">
            <p className="text-[12.5px] text-[var(--ink-2)]">Today</p>
            <p className="break-all font-mono text-[20px] font-bold text-[var(--ink)]">{prefix}.local</p>
          </div>
          <StatusChip status={{ tone: 'neutral', icon: 'dot', label: 'At home only' }} />
        </div>
        <p className="text-[13px] text-[var(--ink-2)]">Each phone and laptop has to trust Yard once before it opens without a warning.</p>
      </section>
      <section aria-label="Recommended" className="flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--coral-line)] bg-[var(--coral-soft)] p-4">
        <div className="flex items-center gap-3">
          <span aria-hidden="true" className="grid h-10 w-10 flex-shrink-0 place-items-center rounded-[12px] bg-[var(--paper)] text-[var(--coral-ink)]">
            <Globe className="h-5 w-5" />
          </span>
          <div className="min-w-0 flex-1">
            <p className="text-[12.5px] text-[var(--ink-2)]">Recommended</p>
            <p className="break-all font-mono text-[20px] font-bold text-[var(--ink)]">
              {prefix}.home.<span className="text-[var(--coral-ink)]">your-domain</span>
            </p>
          </div>
        </div>
        <ul className="flex flex-col gap-1.5" aria-label="What you get">
          {FACTS.map((f) => (
            <li key={f} className="flex items-start gap-2 text-[13px] text-[var(--ink)]">
              <Check className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--coral-ink)]" aria-hidden="true" />
              {f}
            </li>
          ))}
        </ul>
        {isOwner ? (
          <div className="flex flex-wrap items-center gap-3">
            <button type="button" onClick={onStart} className={CORAL_BUTTON}>
              Use my domain
            </button>
            <span className="text-[13px] text-[var(--ink-2)]">Needs a domain you own. No domain? deSEC is free. About 5 minutes.</span>
          </div>
        ) : (
          <p className="text-[13px] text-[var(--ink-2)]">Only the owner can set this up.</p>
        )}
        <More title="How it works">
          <ul className="flex flex-col gap-1.5 text-[13px] text-[var(--ink)]">
            <li>Yard writes one DNS record, *.home.your-domain, with this box’s home address. Nothing outside your home can reach it.</li>
            <li>It gets one certificate from Let’s Encrypt, proven through your DNS provider, and renews it.</li>
            <li>Away from home, Tailscale carries the same name to the box. If the internet is down, the .local names still work.</li>
          </ul>
        </More>
      </section>
    </div>
  );
}
