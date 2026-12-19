/**
 * @file AppRoleChoices.tsx
 * @description The three choices for a person in an app, each with the app's own words (Admin, Member, No access), as radio rows. Used inside the matrix popover.
 * Used by: AccessMatrix.
 */
import { Check } from '@/icons/chrome';
import type { AccessApp, AppChoice, AppRole } from '@/api';

const FALLBACK: Record<'admin' | 'member', string> = { admin: 'Manages the app’s settings', member: 'Uses the app with their own data' };

export function AppRoleChoices({ app, person, role, onPick }: { app: AccessApp; person: string; role: AppRole; onPick: (choice: AppChoice) => void }) {
  // An app outside the suite: Yard cannot give roles inside it, so the choice is whether the person may open it behind Yard's sign-in.
  const rows: { choice: AppChoice; label: string; text: string }[] = app.other
    ? [
        { choice: 'member', label: 'Can open', text: `${person} signs in with Yard to open ${app.name}` },
        { choice: 'none', label: 'No access', text: `${person} won’t get past Yard’s sign-in for ${app.name}` },
      ]
    : [
        { choice: 'admin', label: 'Admin', text: app.roles.admin ?? FALLBACK.admin },
        { choice: 'member', label: 'Member', text: app.roles.member ?? FALLBACK.member },
        { choice: 'none', label: 'No access', text: `${person} won’t see ${app.name}` },
      ];
  const current = role === 'admin' || role === 'member' ? role : 'none';
  return (
    <>
      <p className="px-2.5 pb-0.5 pt-1.5 text-[12.5px] text-[var(--ink-2)]">
        {app.name} for {person}
      </p>
      <div role="radiogroup" aria-label={`${app.name} for ${person}`} className="flex flex-col">
        {rows.map((row) => (
          <button
            key={row.choice}
            type="button"
            role="radio"
            aria-checked={row.choice === current}
            onClick={() => onPick(row.choice)}
            className="flex items-start gap-2.5 rounded-[var(--radius-tree)] px-2.5 py-2 text-left hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
          >
            <span aria-hidden="true" className="mt-0.5 grid h-4 w-4 flex-shrink-0 place-items-center text-[var(--coral-strong)]">
              {row.choice === current ? <Check className="h-4 w-4" /> : null}
            </span>
            <span className="min-w-0">
              <span className="block text-[13.5px] font-medium text-[var(--ink)]">{row.label}</span>
              <span className="block text-[12.5px] text-[var(--ink-2)]">{row.text}</span>
            </span>
          </button>
        ))}
      </div>
    </>
  );
}
