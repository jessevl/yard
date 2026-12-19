/**
 * @file GatePanel.tsx
 * @description What the public sign-in name shows once someone is signed in and was not sent here by an app: that they are signed in, that the apps open from their own addresses, and Sign out. Nothing of Yard itself is reachable on this name, so there is nothing else to show.
 * Used by: the root layout on the public sign-in name.
 */
import { useAuthStore } from '@/stores/authStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { YardAuthShell } from './YardAuthShell';

export function GatePanel() {
  const me = useAuthStore((s) => s.me);
  const signOut = useAuthStore((s) => s.signOut);
  return (
    <YardAuthShell title="You are signed in" subtitle={me ? `Signed in as ${me.name || me.linuxName}.` : undefined}>
      <div data-testid="gate-panel" className="flex flex-col gap-4">
        <p className="text-[13.5px] text-[var(--ink-2)]">Open your app from its own address. It sends you back here to sign in when it needs to, and you only get the apps you have.</p>
        <button type="button" className={`${OUTLINE_BUTTON} self-start`} onClick={() => void signOut()}>
          Sign out
        </button>
      </div>
    </YardAuthShell>
  );
}
