/**
 * @file AuthorizePage.tsx
 * @description Where a suite app sends the browser to sign in with Yard (docs/api/suite-accounts.md): /authorize?client_id=…&redirect_uri=…&state=…&nonce=…. It works for members and admins; when nobody is signed in the root layout shows Yard's sign-in first and this page continues after it. It asks the server for the token and navigates to the app's callback. A person without the app gets a calm page ("You don't have Drift yet. Ask Jelle."), and a bad client or address gets an error page and never a redirect.
 * Used by: the root layout and the /authorize route.
 */
import { useEffect, useRef, useState } from 'react';
import { ClientResponseError } from 'pocketbase';
import { authorizeApp, requestErrorMessage, type AuthorizeQuery } from '@/api';
import { YardAuthShell } from '@/features/auth/YardAuthShell';
import { OUTLINE_BUTTON } from '@/ui/controls';

type Outcome = { kind: 'working' } | { kind: 'no-access'; app: string; owner: string } | { kind: 'error'; message: string };

const FIELDS = ['client_id', 'redirect_uri', 'response_type', 'response_mode', 'scope', 'state', 'nonce'] as const;

/** The query the app sent, field by field (a missing one is ""). */
function readQuery(search: string): AuthorizeQuery {
  const params = new URLSearchParams(search);
  return Object.fromEntries(FIELDS.map((f) => [f, params.get(f) ?? ''])) as unknown as AuthorizeQuery;
}

export function AuthorizePage() {
  const [outcome, setOutcome] = useState<Outcome>({ kind: 'working' });
  const started = useRef(false);

  useEffect(() => {
    // Once: the token is single use, and a second request would only issue another.
    if (started.current) return;
    started.current = true;
    authorizeApp(readQuery(window.location.search))
      .then(({ redirect }) => window.location.replace(redirect))
      .catch((error: unknown) => {
        const data = error instanceof ClientResponseError ? (error.response.data as { kind?: string; app?: string; owner?: string }) : {};
        if (data.kind === 'no-access') setOutcome({ kind: 'no-access', app: data.app ?? 'this app', owner: data.owner ?? '' });
        else setOutcome({ kind: 'error', message: requestErrorMessage(error, 'Yard did not answer. Check that you are on the home network, then try again.') });
      });
  }, []);

  if (outcome.kind === 'no-access') {
    return (
      <YardAuthShell title={`You don’t have ${outcome.app} yet`} subtitle={outcome.owner ? `Ask ${outcome.owner}.` : 'Ask the person who runs this server.'}>
        <div data-testid="authorize-no-access" className="flex flex-col gap-4">
          <p className="text-[13.5px] text-[var(--ink-2)]">They can give you {outcome.app} in Yard, under People. Nothing was changed.</p>
          <a href="/" className={`${OUTLINE_BUTTON} self-start`}>
            Back to Yard
          </a>
        </div>
      </YardAuthShell>
    );
  }
  if (outcome.kind === 'error') {
    return (
      <YardAuthShell title="This sign-in link doesn’t work" subtitle="Yard did not send you anywhere.">
        <div data-testid="authorize-error" role="alert" className="flex flex-col gap-4">
          <p className="text-[13.5px] text-[var(--ink-2)]">{outcome.message}</p>
          <p className="text-[13.5px] text-[var(--ink-2)]">Open the app again and choose Continue with Yard.</p>
          <a href="/" className={`${OUTLINE_BUTTON} self-start`}>
            Back to Yard
          </a>
        </div>
      </YardAuthShell>
    );
  }
  return (
    <YardAuthShell title="Signing you in…" subtitle="Yard is taking you back to the app.">
      <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
        One moment.
      </p>
    </YardAuthShell>
  );
}
