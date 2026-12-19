/**
 * @file RootLayout.tsx
 * @description Decides what to show from the session, whatever the URL: a loader while starting, setup while no admin exists, sign-in when signed out, the app shell when ready, and a retry screen, with the container off its bay, when Yard did not answer. Applies the theme on every screen.
 * Based on drift@62684fe:frontend/src/app/RootLayout.tsx (Yard has no public pages, workspaces or service worker).
 * Used by: routes/__root.tsx.
 */
import { useEffect } from 'react';
import { Button } from '@frameer/components';
import { PasswordPage } from '@/features/auth/PasswordPage';
import { SetupWizard } from '@/features/firstrun/SetupWizard';
import { SignInPage } from '@/features/auth/SignInPage';
import { StackingPicture } from '@/pictures/loading';
import { SlippedPicture } from '@/pictures/moments';
import { YardEmptyPictures } from '@/pictures/empty';
import { followAuthToken, useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { AuthorizePage } from '@/features/authorize/AuthorizePage';
import { GatePanel } from '@/features/auth/GatePanel';
import { ForwardAuthPage } from '@/features/network/ForwardAuthPage';
import { MemberShell } from '@/features/account/MemberShell';
import { AppShell } from './AppShell';
import { ThemeInitializer } from './ThemeInitializer';

/** Frameer's own chrome (chevrons, toasts, banners, empty states) draws the Drift line set by default, the same drawings as icons/chrome; Yard has no custom icons, so it needs no ChromeIconsProvider. */
export function RootLayout() {
  return (
    <YardEmptyPictures>
      <ThemeInitializer />
      <Session />
    </YardEmptyPictures>
  );
}

/** The own-password page needs no session: it shows before sign-in and before setup. */
function isPasswordPath(): boolean {
  return window.location.pathname.replace(/\/+$/, '') === '/password';
}

function Session() {
  const phase = useAuthStore((s) => s.phase);
  const errorMessage = useAuthStore((s) => s.errorMessage);
  const start = useAuthStore((s) => s.start);

  useEffect(() => {
    void start();
    return followAuthToken();
  }, [start]);

  if ((phase === 'signed-out' || phase === 'setup') && isPasswordPath()) return <PasswordPage />;

  switch (phase) {
    case 'starting':
      return <Loading />;
    case 'setup':
      return <SetupWizard />;
    case 'signed-out':
      return <SignInPage />;
    case 'error':
      return (
        <main className="flex min-h-dvh flex-col items-center justify-center gap-4 bg-[var(--canvas)] p-4 text-center">
          <SlippedPicture className="h-[120px] w-[168px]" />
          <h1 className="text-xl font-semibold text-[var(--ink)]">Yard could not start</h1>
          <p className="max-w-md text-sm text-[var(--ink-2)]">{errorMessage}</p>
          <Button variant="primary" onClick={() => void start()}>
            Try again
          </Button>
        </main>
      );
    case 'ready':
      return <ReadyGate />;
  }
}

/** A suite app's sign-in link: any signed-in person, member or admin, before the first-run wizard and the shell. */
function isAuthorizePath(): boolean {
  return window.location.pathname.replace(/\/+$/, '') === '/authorize';
}

/** An app's forward-auth hand-off: signed in, the browser asks for a grant for the app's own name. */
function isForwardAuthPath(): boolean {
  return window.location.pathname.replace(/\/+$/, '') === '/forward-auth';
}

/** Signed in: a member gets Your account; an admin the first-run wizard until it is finished or skipped, then the app. The progress is the server's, so a reload resumes it. */
function ReadyGate() {
  const me = useAuthStore((s) => s.me);
  const gate = useAuthStore((s) => s.gate);
  if (isAuthorizePath()) return <AuthorizePage />;
  // A member opens an app through Yard's sign-in too, and on the public sign-in name nobody gets the shell.
  if (isForwardAuthPath() && (gate || me?.role === 'member')) return <ForwardAuthPage bare />;
  if (gate) return <GatePanel />;
  // A member sees only Your account: the wizard and the shell are for admins.
  if (me?.role === 'member') return <MemberShell />;
  return <AdminGate />;
}

function AdminGate() {
  const loaded = useWizardStore((s) => s.loaded);
  const finished = useWizardStore((s) => s.finished);

  useEffect(() => {
    void useWizardStore.getState().load();
  }, []);

  if (!loaded) return <Loading />;
  return finished ? <AppShell /> : <SetupWizard />;
}

/** The start screen: containers stack while Yard starts; the words are the status. */
function Loading() {
  return (
    <div className="flex min-h-dvh flex-col items-center justify-center gap-2 bg-[var(--canvas)]" role="status" aria-label="Loading">
      <StackingPicture />
      <p className="text-sm text-[var(--ink-2)]">Starting Yard…</p>
    </div>
  );
}
