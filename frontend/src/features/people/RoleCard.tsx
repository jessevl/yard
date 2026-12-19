/**
 * @file RoleCard.tsx
 * @description The two roles: a role tag as a person's card shows it (Admin with a shield, neutral; Member as a quiet pill; Owner for the first admin), and the two roles explained side by side at the end of the page.
 * Used by: PersonCard and the People page.
 */
import type { Role } from '@/api';
import { Shield } from '@/icons/chrome';
import { ROLE_LABEL } from './peopleText';

export function RoleTag({ role, owner = false }: { role: Role; owner?: boolean }) {
  return role === 'admin' ? (
    <span className="inline-flex h-6 flex-shrink-0 items-center gap-[5px] rounded-full bg-[var(--paper)] pl-[7px] pr-[9px] text-[12px] font-[550] text-[var(--ink)] shadow-[inset_0_0_0_1px_var(--line-2)]">
      <Shield className="h-3.5 w-3.5" aria-hidden="true" />
      {owner ? 'Owner' : ROLE_LABEL.admin}
    </span>
  ) : (
    <span className="inline-flex h-6 flex-shrink-0 items-center rounded-full bg-[var(--paper-3)] px-[9px] text-[12px] font-[550] text-[var(--ink)]">{ROLE_LABEL.member}</span>
  );
}

const ROLES: readonly { role: Role; text: string }[] = [
  { role: 'admin', text: 'Everything: apps, disks, shares, backups, updates, people. Can also get a login on the server itself, with SSH keys and sudo.' },
  { role: 'member', text: 'Signs in to Yard to see their own account, their apps and their shares, and opens the shares they are given from a computer. Can’t manage anything and has no login on the server.' },
];

export function RoleCard() {
  return (
    <section aria-label="What each role can do" className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(300px,1fr))]">
      {ROLES.map(({ role, text }) => (
        <div key={role} className="flex items-center gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-3">
          <RoleTag role={role} />
          <p className="min-w-0 flex-1 text-[13px] text-[var(--ink-2)]">{text}</p>
        </div>
      ))}
    </section>
  );
}
