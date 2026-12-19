/**
 * @file ForwardAuthPage.tsx
 * @description The page `/forward-auth?rd=<url>` that the proxy sends a browser to when an app has Yard sign-in in front. The root layout has already made the person sign in to Yard (and brings them back to this address afterwards), so here Yard only asks for a one-time grant for the app's name and navigates to the address it returns, which sets the app's cookie and lands on the page they wanted. Admins reach it inside the shell; members, and anyone on the public sign-in name, see it as a plain sign-in screen (`bare`). The server decides who may open which app: a person without the app gets its words, not a redirect.
 * Used by: the /forward-auth route and the root layout.
 */
import { useEffect, useRef, useState } from 'react';
import { grantForwardAuth, requestErrorMessage } from '@/api';
import { Spinner } from '@frameer/components/ui/Spinner';
import { YardAuthShell } from '@/features/auth/YardAuthShell';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { hostOf, readReturnTarget, safeDestination } from './forwardTarget';

export function ForwardAuthPage({ search = typeof window === 'undefined' ? '' : window.location.search, go = (url: string) => window.location.assign(url), bare = false }: { search?: string; go?: (url: string) => void; bare?: boolean }) {
  const target = readReturnTarget(search);
  const [error, setError] = useState<string | null>(target ? null : 'This page is opened by the proxy when an app asks you to sign in. The address to return to is missing.');
  const started = useRef(false);

  useEffect(() => {
    // Strict mode runs effects twice; a grant works once, so ask once.
    if (!target || started.current) return;
    started.current = true;
    grantForwardAuth(target)
      .then((url) => {
        const destination = safeDestination(url);
        if (destination) go(destination);
        else setError('Yard sent an address it cannot follow.');
      })
      .catch((reason: unknown) => setError(requestErrorMessage(reason, 'Yard could not sign you in to that app.')));
  }, [target, go]);

  const host = target ? hostOf(target) : '';

  const content = (
    <>
      {error ? (
        <>
          <ErrorLine message={error} />
          {target ? (
            <div>
              <button
                type="button"
                className={OUTLINE_BUTTON}
                onClick={() => {
                  started.current = false;
                  setError(null);
                  window.location.reload();
                }}
              >
                Try again
              </button>
            </div>
          ) : null}
        </>
      ) : (
        <p role="status" className="flex items-center gap-2 text-[13.5px] text-[var(--ink-2)]">
          <Spinner size={16} />
          You are signed in to Yard. Opening {host || 'the app'}…
        </p>
      )}
    </>
  );
  if (bare) {
    return (
      <YardAuthShell title="Signing you in" subtitle={host ? `Taking you to ${host}` : undefined}>
        <div data-testid="forward-auth-page" className="flex flex-col gap-4">
          {content}
        </div>
      </YardAuthShell>
    );
  }
  return (
    <Page testId="forward-auth-page">
      <PageHeader title="Signing you in" sub={host ? `Taking you back to ${host}` : undefined} />
      {content}
    </Page>
  );
}
