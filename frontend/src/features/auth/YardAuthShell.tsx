/**
 * @file YardAuthShell.tsx
 * @description The signed-out layout as Yard fills Frameer's `AuthShell` (`split`): the form on the left under the Yard brand (AuthBrand) and a chip naming this server ("yard.home · online · v0.3.0", Frameer's serverStatusLine from the public /api/health answer), and on wide screens the sign-in art on the right. The footnote is Yard's own: it says where Yard answers.
 * Used by: SignInPage and PasswordPage.
 */
import { useEffect, useState, type ReactNode } from 'react';
import { AuthShell, ServerStatusChip } from '@frameer/shell/AuthShell';
import { AuthBrand, serverStatusLine } from '@frameer/shell/AuthParts';
import { getHealth } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { SignInArt } from './SignInArt';

/** The chip under the brand: this server's host name, whether /api/health answered, and its version. */
function ServerStatus() {
  const [health, setHealth] = useState<{ version: string } | 'failed' | null>(null);
  useEffect(() => {
    let live = true;
    getHealth()
      .then((answer) => live && setHealth({ version: answer.version }))
      .catch(() => live && setHealth('failed'));
    return () => {
      live = false;
    };
  }, []);
  const line = serverStatusLine({
    name: window.location.hostname,
    version: typeof health === 'object' && health ? health.version : '',
    loading: health === null,
    failed: health === 'failed',
  });
  return <ServerStatusChip online={line.online}>{line.text}</ServerStatusChip>;
}

/** `clearTabBar`: signed in, the page sits in the app shell on a phone, so its last line must scroll clear of the tab bar. */
export function YardAuthShell({ title, subtitle, children, clearTabBar = false }: { title: string; subtitle?: string; children: ReactNode; clearTabBar?: boolean }) {
  // On the public sign-in name there is no health answer to show and Yard itself is not here.
  const gate = useAuthStore((s) => s.gate);
  return (
    <AuthShell
      variant="split"
      brand={<AuthBrand app="yard" name="Yard" />}
      status={gate ? undefined : <ServerStatus />}
      title={title}
      subtitle={subtitle}
      footnote={
        <>
          {gate ? 'This name only signs you in to your apps. Yard itself is on your home network.' : 'Yard answers only on your home network and tailnet.'}
          {clearTabBar ? <span aria-hidden="true" className="block h-32 md:hidden" /> : null}
        </>
      }
      art={<SignInArt />}
    >
      {children}
    </AuthShell>
  );
}
