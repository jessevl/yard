/**
 * @file GateRow.tsx
 * @description The "Sign in from the internet" row (the gate): Off, a "Set up" button; On, the sign-in name. "Set up" and "Details" open the gate's own card (its name, switch and what the name answers). The menu holds the certificate authority (Let's Encrypt by default) in its own dialog.
 * Used by: InternetPage.
 */
import { useState } from 'react';
import { Lock } from '@/icons/chrome';
import { useNetworkStore } from '@/stores/networkStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { RowMenu } from '@/ui/RowMenu';
import { AcmeCard } from './AcmeCard';
import { GateCard } from './GateCard';

export function GateRow() {
  const gate = useNetworkStore((s) => s.gate);
  const [open, setOpen] = useState(false);
  const [authority, setAuthority] = useState(false);
  const on = gate?.enabled === true;
  return (
    <section aria-label="Sign in from the internet" className="flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4" data-testid="gate-row">
      <div className="flex flex-wrap items-center gap-3">
        <span aria-hidden="true" className="grid h-10 w-10 flex-shrink-0 place-items-center rounded-[12px] bg-[var(--paper-3)] text-[var(--ink-2)]">
          <Lock className="h-5 w-5" />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[15px] font-[650] text-[var(--ink)]">Sign in from the internet</h3>
          <p className="text-[13px] text-[var(--ink-2)]" data-testid="gate-summary">
            {on ? `On · ${gate?.host}` : 'Off · lets people sign in to Yard from outside, on one name'}
          </p>
        </div>
        <button type="button" aria-expanded={open} onClick={() => setOpen((v) => !v)} className={OUTLINE_BUTTON}>
          {on ? (open ? 'Hide details' : 'Details') : open ? 'Hide' : 'Set up'}
        </button>
        <RowMenu label="Sign in from the internet actions" items={[{ label: 'Certificate authority…', onSelect: () => setAuthority(true) }]} />
      </div>
      {open ? <GateCard bare /> : null}
      {authority ? (
        <Dialog title="Certificate authority" onClose={() => setAuthority(false)} size="lg">
          <AcmeCard bare />
        </Dialog>
      ) : null}
    </section>
  );
}
