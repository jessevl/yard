/**
 * @file DatabaseAdminSection.tsx
 * @description "Database admin" in the side panel of a suite app that runs on PocketBase, for the owner only: a switch, off by default, that serves PocketBase's dashboard at /_/ and restarts the app. When Yard manages the app's accounts the sign-in is the app's own database admin account: switching on makes it with a new random password and shows the e-mail and the password once, with Copy buttons and the link (the password is kept in memory only; "New password" makes another); switching off removes the account. The proxy answers /_/ to home and tailnet clients only, public routes included, so the sentence says so. The link shows only while the switch is on; progress shows as the switch waiting and a failure as the error line.
 * Used by: AppPanel.
 */
import { useEffect, useState } from 'react';
import { isSuiteId, type App, type SuiteId } from '@/api';
import { Check, Copy, Database } from '@/icons/chrome';
import { useAuthStore } from '@/stores/authStore';
import { useDbAdminStore } from '@/stores/dbAdminStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { Switch } from './AppPanelSections';
import { primaryRoute } from './updates/routeText';

function CopyRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-[13px] border border-[var(--line)] bg-[var(--paper)] px-3 py-2">
      <span className="w-16 text-[12px] text-[var(--ink-2)]">{label}</span>
      <code className="min-w-0 flex-1 select-all break-all font-mono text-[12px] text-[var(--ink)]">{value}</code>
      <button type="button" className={OUTLINE_BUTTON} aria-label={`Copy ${label.toLowerCase()}`} onClick={() => void copy()}>
        {copied ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
        {copied ? 'Copied' : 'Copy'}
      </button>
    </div>
  );
}

export function DatabaseAdminSection({ app }: { app: App }) {
  const isOwner = useAuthStore((s) => s.me?.owner === true);
  const state = useDbAdminStore((s) => s.apps[app.slug]);
  const login = useDbAdminStore((s) => s.logins[app.slug]);
  const busy = useDbAdminStore((s) => s.busy);
  const error = useDbAdminStore((s) => s.errors[app.slug] ?? '');
  const route = primaryRoute(useUpdatesStore((s) => s.routes?.[app.slug]));
  useEffect(() => {
    if (isSuiteId(app.slug)) void useDbAdminStore.getState().load();
  }, [app.slug]);
  useEffect(() => () => useDbAdminStore.getState().forget(app.slug), [app.slug]);
  if (!state?.available || !isOwner) return null;

  const host = route?.host ?? `${app.slug}.local`;
  const link = `https://${host}/_/`;
  const working = busy === app.slug;
  return (
    <PanelSection title="Database admin">
      <Property icon={Database} label="Database admin">
        {working ? <span className="text-[12.5px] text-[var(--ink-2)]">Restarting…</span> : null}
        <Switch label={`Database admin for ${app.name}`} checked={state.on} busy={busy !== null} onChange={(on) => void useDbAdminStore.getState().set(app.slug as SuiteId, on)} />
      </Property>
      <ErrorLine message={error || null} />
      {state.managed && login ? (
        <>
          <CopyRow label="E-mail" value={login.email} />
          <CopyRow label="Password" value={login.password} />
          <PanelNote>
            Shown once: copy the password now, Yard does not keep it. It works only at home or on Tailscale, at{' '}
            <a href={link} target="_blank" rel="noreferrer" className="text-[var(--coral-ink)] hover:underline">
              {link}
            </a>
            .
          </PanelNote>
        </>
      ) : null}
      {state.managed && state.on && !login ? (
        <div>
          <button type="button" className={OUTLINE_BUTTON} disabled={busy !== null} onClick={() => void useDbAdminStore.getState().newLogin(app.slug as SuiteId)}>
            New password
          </button>
        </div>
      ) : null}
      <PanelNote>
        PocketBase&rsquo;s dashboard at{' '}
        {state.on ? (
          <a href={link} target="_blank" rel="noreferrer" className="text-[var(--coral-ink)] hover:underline">
            {link}
          </a>
        ) : (
          link
        )}{' '}
        &mdash;{' '}
        {state.managed
          ? 'its own database admin account, made when you switch it on and removed when you switch it off. Home network and Tailscale only.'
          : 'sign in with the owner’s e-mail and password. Home network and Tailscale only.'}
      </PanelNote>
    </PanelSection>
  );
}
