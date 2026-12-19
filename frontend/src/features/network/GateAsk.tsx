/**
 * @file GateAsk.tsx
 * @description "Yard sign-in on <name> needs Sign in from the internet": the question a route's lock asks when a public app that is not a suite app is to have Yard's sign-in in front while the gate is off. It explains what the gate does and turns it on in place (the name asked first when none is saved; only the owner can); once it is on, the caller carries on with the lock.
 * Used by: RouteRows.
 */
import { useEffect } from 'react';
import { useAuthStore } from '@/stores/authStore';
import { useNetworkStore } from '@/stores/networkStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { GateSwitch } from './GateSwitch';

export function GateAsk({ host, onClose, onOn }: { host: string; onClose: () => void; /** Called once the gate is on. */ onOn: () => void }) {
  const owner = useAuthStore((s) => s.me?.owner === true);
  const on = useNetworkStore((s) => s.gate?.enabled === true);
  useEffect(() => {
    if (on) onOn();
  }, [on, onOn]);
  return (
    <Dialog
      title="Turn on Sign in from the internet?"
      onClose={onClose}
      footer={
        <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
          Cancel
        </button>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p>
          <span className="font-mono">{host}</span> is on the internet. Yard’s sign-in can stand in front of it only through Sign in from the internet: people sign in on one name of their own, with a password and a two-step code, and then come back to the app. Admins always get in; you pick the others in People › Access.
        </p>
        <GateSwitch owner={owner} />
      </div>
    </Dialog>
  );
}
