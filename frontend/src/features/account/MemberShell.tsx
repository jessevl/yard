/**
 * @file MemberShell.tsx
 * @description What a member sees after signing in: no rail, no sections, only Your account (their details, apps and shares) under a slim bar with Yard's name and the same account button as the rail (theme, Sign out). Admins use the full shell and reach the same page at /account.
 * Used by: the root layout when the signed-in person is a member.
 */
import { useAuthStore } from '@/stores/authStore';
import { AccountMenu } from '@/shell/AccountMenu';
import { AccountPage } from './AccountPage';

export function MemberShell() {
  const me = useAuthStore((s) => s.me);
  return (
    <div className="min-h-dvh bg-[var(--canvas)]" data-testid="member-shell">
      <header className="mx-auto flex max-w-[1040px] flex-wrap items-center gap-3 px-3.5 pb-1 pt-4 md:px-7 md:pt-6">
        <span className="text-[17px] font-bold tracking-[-0.02em] text-[var(--ink)]">Yard</span>
        <span className="min-w-0 flex-1 truncate text-[13px] text-[var(--ink-2)]">{me?.name || me?.linuxName}</span>
        <AccountMenu />
      </header>
      <main className="mx-auto max-w-[1040px]">
        <AccountPage standalone />
      </main>
    </div>
  );
}
