/**
 * @file OpenSheet.tsx
 * @description "Open <app> to the internet?": the public name (a name on your own domain, never under the home domain), who gets in, and three lines on what Yard does (writes the name, gets the certificate and keeps it current) and what you do (forward one port). Who gets in depends on the app: a suite app signs in with Yard through "Sign in from the internet" (offered to turn on when it is off), any other app has two choices: Yard's sign-in for admins and the people chosen in People › Access (recommended; it needs the gate, which the sheet offers to turn on in place) or the app's own login, which the person confirms. Its admin pages are confirmed blocked either way. A route on a .local name keeps its home names: the public name is saved as a route of its own with the same app and target. Saving sends the person to From the internet, where the stations follow.
 * Used by: RouteRows and the From the internet page.
 */
import { useEffect, useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { requestErrorMessage, type Route } from '@/api';
import { Globe, Lock, Server } from '@/icons/chrome';
import { useAuthStore } from '@/stores/authStore';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { AppLink } from '@frameer/shell/AppLink';
import { Field, Option, SwitchRow } from './fields';
import { alwaysLocked, isLocalName, publicNameProblem, suggestPublicName, toForm, toInput } from './routeForm';
import { GateSwitch } from './GateSwitch';

const FACT = 'flex items-start gap-2.5 text-[13px] text-[var(--ink)]';

function appName(route: Route): string {
  return route.app ? route.app.charAt(0).toUpperCase() + route.app.slice(1) : route.host.replace(/\.local$/, '');
}

export function OpenSheet({ route, onClose, onDone }: { route: Route; onClose: () => void; /** Called once the route is open, before the page moves on (the editor closes its panel). */ onDone?: () => void }) {
  const router = useRouter({ warn: false });
  const { routes, gate, steps, loadSteps } = useNetworkStore();
  const homeDomain = useHomeDomainStore((s) => (s.status?.configured ? s.status.domain : ''));
  const owner = useAuthStore((s) => s.me?.owner === true);
  const suite = alwaysLocked(route);
  const gateOn = gate?.enabled === true;
  const [name, setName] = useState(() => suggestPublicName(route, { publicHosts: routes.filter((r) => r.public).map((r) => r.host), gateHost: gate?.host ?? '', homeDomain }));
  // Who gets in for an app outside the suite: Yard's sign-in (recommended) or the app's own login.
  const [guard, setGuard] = useState<'yard' | 'own'>(route.public && !route.forwardAuth ? 'own' : 'yard');
  const [appLogin, setAppLogin] = useState(route.checklist.appLogin);
  const [adminBlocked, setAdminBlocked] = useState(route.checklist.adminBlocked);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    void loadSteps(true);
  }, [loadSteps]);

  const host = name.trim().toLowerCase();
  const nameProblem = publicNameProblem(host, homeDomain);
  const viaYard = suite || guard === 'yard';
  const blocker = nameProblem || (viaYard && !gateOn ? 'Turn on Sign in from the internet first, or let the app’s own login guard it.' : suite ? '' : guard === 'own' && !appLogin ? 'Confirm that the app has its own login.' : !adminBlocked ? 'Confirm that its admin pages are blocked.' : '');
  const ports = steps ? steps.ports.join(' and ') : '443';
  const lan = steps?.lanAddresses[0];
  const label = appName(route);

  const go = async () => {
    setSaving(true);
    setError(null);
    try {
      const base = toForm(route);
      const input = toInput({ ...base, host, public: true, forwardAuth: viaYard, appLogin: viaYard || appLogin, adminBlocked: suite || adminBlocked, homeHttp: false });
      // A .local route keeps its home names; the public name is a route of its own (an existing one with that name is updated).
      const existing = isLocalName(route.host) ? routes.find((r) => r.host === host) : route;
      await useNetworkStore.getState().save(existing?.id ?? null, input);
      onClose();
      onDone?.();
      void router?.navigate({ to: '/network/internet' });
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not open the route.'));
      setSaving(false);
    }
  };

  return (
    <Dialog
      title={`Open ${label} to the internet?`}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={saving || blocker !== ''} onClick={() => void go()}>
            {saving ? 'Opening…' : 'Open to the internet'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p className="text-[13px] text-[var(--ink-2)]">It gets a public name. Home and away stay as they are.</p>
        <Field label="Public name" placeholder="photos.example.net" autoCapitalize="none" spellCheck={false} value={name} onChange={setName} help={nameProblem || (homeDomain ? `On your own domain, not under ${homeDomain}.` : 'On your own domain.')} data-autofocus />
        <div className="flex flex-col gap-2">
          <span className="text-[12.5px] font-[550]">Who gets in</span>
          {suite ? (
            <div className="flex flex-col gap-2 rounded-2xl bg-[var(--paper-3)] p-3.5">
              <p className="font-[600]">People who sign in to Yard</p>
              <p className="text-[12.5px] text-[var(--ink-2)]">Password and two-step code first, then {label}. This goes through Sign in from the internet.</p>
              {gateOn ? null : <GateSwitch owner={owner} />}
            </div>
          ) : (
            <div role="radiogroup" aria-label="Who gets in" className="flex flex-col gap-2">
              <Option on={guard === 'yard'} title="Yard sign-in (people you choose)" onPick={() => setGuard('yard')}>
                Recommended. Password and two-step code first, then {label}. Admins always get in; you choose the others in{' '}
                <AppLink href="/people" className="text-[var(--coral-ink)] underline">
                  People › Access
                </AppLink>
                . This goes through Sign in from the internet.
              </Option>
              {guard === 'yard' && !gateOn ? (
                <div className="rounded-2xl bg-[var(--paper-3)] p-3.5">
                  <GateSwitch owner={owner} />
                </div>
              ) : null}
              <Option on={guard === 'own'} title="The app’s own login" onPick={() => setGuard('own')}>
                {label} guards itself; Yard’s sign-in comes off on this name. You confirm:
              </Option>
              {guard === 'own' ? (
                <div className="flex flex-col gap-1 rounded-2xl bg-[var(--paper-3)] p-3.5">
                  <SwitchRow label={`${label} has its own login`} checked={appLogin} onChange={setAppLogin} />
                </div>
              ) : null}
              <div className="rounded-2xl bg-[var(--paper-3)] px-3.5 py-1.5">
                <SwitchRow label="Its admin pages are blocked" checked={adminBlocked} onChange={setAdminBlocked} />
              </div>
            </div>
          )}
        </div>
        <ul className="flex flex-col gap-2.5 rounded-2xl bg-[var(--paper-3)] p-3.5">
          <li className={FACT}>
            <Globe className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
            <span>Yard publishes the name and keeps it pointing at your home.</span>
          </li>
          <li className={FACT}>
            <Lock className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
            <span>Yard gets the certificate and renews it by itself.</span>
          </li>
          <li className={FACT}>
            <Server className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
            <span>
              <b className="font-[600]">Your part:</b> forward port{ports.includes('and') ? 's' : ''} {ports} to {lan ?? 'this box'}.
            </span>
          </li>
        </ul>
        {blocker && !nameProblem ? (
          <p role="status" className="text-[13px] text-[var(--ink-2)]">
            {blocker}
          </p>
        ) : null}
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}
