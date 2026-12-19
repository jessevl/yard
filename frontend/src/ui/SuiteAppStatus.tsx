/**
 * @file SuiteAppStatus.tsx
 * @description What Yard says about an installed suite app: still setting up, "did not start" with Try again (a full deploy of the files Yard wrote, then the claim: usually the image was private and a registry sign-in was missing), "Open <app> to finish its setup" while it holds the one-time link, "Get a new setup link" when the link has expired and the app's claim may still be open, or the way back in once the app is set up. Every suite app has "Reset the admin password" here: none of them can e-mail a reset link under Yard. Yard never learns a password and is never a superuser of an app.
 * Used by: the first-run apps step and the suite section of New app.
 */
import { useState } from 'react';
import type { ClaimLink, SuiteApp } from '@/api';
import { Spinner } from '@frameer/components/ui/Spinner';
import { AppLink } from '@frameer/shell/AppLink';
import { ExternalLink } from '@/icons/chrome';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ResetAdminPassword } from '@/ui/ResetAdminPassword';
import { useSuiteStore } from '@/stores/suiteStore';

interface Props {
  app: SuiteApp;
  /** Where the app answers: its sign-in page. */
  address: string;
  link?: ClaimLink;
  /** The admin's e-mail as typed in the install form, when this browser still has it. */
  email?: string;
  /** Link a failed app to its page under Apps; off in the wizard, which has no Apps page yet. */
  detailsLink?: boolean;
}

function until(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export function SuiteAppStatus({ app, address, link, email = '', detailsLink = true }: Props) {
  const [resetting, setResetting] = useState(false);
  const refresh = useSuiteStore((s) => s.refresh);
  const refreshing = useSuiteStore((s) => s.refreshing === app.id);
  const refreshError = useSuiteStore((s) => s.refreshErrors[app.id] ?? '');
  const canRefresh = app.claim === 'expired' || app.claim === 'failed';

  if (app.state === 'deploying' || app.claim === 'pending') {
    return (
      <p role="status" className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
        <Spinner size={16} />
        {app.state === 'deploying' ? `Installing ${app.name}…` : `Setting up ${app.name}…`}
      </p>
    );
  }
  if (app.state === 'failed') {
    return <FailedInstall app={app} detailsLink={detailsLink} />;
  }

  return (
    <div className="flex flex-col gap-2">
      {link ? (
        <div className="flex flex-wrap items-center gap-2">
          <a href={link.url} target="_blank" rel="noreferrer" className={CORAL_BUTTON}>
            Open {app.name} to finish its setup
            <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
          </a>
          <span className="text-[12.5px] text-[var(--ink-2)]">The link works once{until(link.expiresAt) ? ` and until ${until(link.expiresAt)}` : ''}.</span>
        </div>
      ) : (
        <div className="flex flex-col gap-2">
          {app.claim === 'failed' ? (
            <p className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
              Yard could not hand {app.name} its setup link.
            </p>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            {canRefresh ? (
              <button type="button" className={CORAL_BUTTON} disabled={refreshing} onClick={() => void refresh(app.id)}>
                Get a new setup link
              </button>
            ) : null}
            <a href={address} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON}>
              Open {app.name}
              <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
            </a>
            <button type="button" className={OUTLINE_BUTTON} onClick={() => setResetting(true)}>
              Reset the admin password
            </button>
          </div>
          {refreshError ? (
            <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
              {refreshError}
            </p>
          ) : null}
          <p className="text-[12.5px] text-[var(--ink-2)]">If the setup link has expired or the password is lost, reset it here.</p>
        </div>
      )}
      {resetting ? <ResetAdminPassword id={app.id} name={app.name} email={email} onClose={() => setResetting(false)} /> : null}
    </div>
  );
}

/** A suite app whose deploy failed: why it usually happens, and Try again (the install endpoint deploys the written files again). */
function FailedInstall({ app, detailsLink }: { app: SuiteApp; detailsLink: boolean }) {
  const install = useSuiteStore((s) => s.install);
  const trying = useSuiteStore((s) => s.installing === app.id);
  const busy = useSuiteStore((s) => s.installing !== null);
  const error = useSuiteStore((s) => s.installErrors[app.id] ?? '');
  return (
    <div className="flex flex-col gap-2">
      <p className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
        {app.name} did not start. When its image is private, Yard needs a sign-in for its registry first.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={CORAL_BUTTON} disabled={busy} aria-busy={trying} onClick={() => void install(app.id)}>
          {trying ? 'Trying again…' : 'Try again'}
        </button>
        {detailsLink ? (
          <AppLink href={`/apps/${app.id}`} className="text-[13px] text-[var(--coral-ink)] underline">
            See what went wrong
          </AppLink>
        ) : null}
      </div>
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}
    </div>
  );
}
