/**
 * @file HostTerminalPage.tsx
 * @description The host terminal: a login shell on the server itself, as the signed-in admin's own Linux account (their groups and sudo rights, never root), in the same terminal view the container shells use. Keystrokes and output are never recorded; opening and closing a shell are. The rail's Terminal entry opens this page.
 * Used by: the /host/terminal route.
 */
import { lazy, Suspense } from 'react';
import { openHostShellTicket } from '@/api';
import { Card } from '@/ui/Card';
import { Page, PageHeader } from '@/ui/Page';

const Terminal = lazy(() => import('@/ui/terminal/Terminal').then((m) => ({ default: m.Terminal })));

export function HostTerminalPage() {
  return (
    <Page testId="host-terminal-page">
      <PageHeader title="Terminal" sub="A shell on this server, as your own account. Closing the tab ends it, and it closes after 30 minutes idle." />
      <Card label="Host shell">
        <Suspense fallback={<p className="text-[13px] text-[var(--ink-2)]">Loading the terminal…</p>}>
          <Terminal target="host" open={openHostShellTicket} label="Shell on the server" failText="Yard could not open a shell on the server." />
        </Suspense>
      </Card>
      <p className="text-[12.5px] text-[var(--ink-2)]">Needs an account for you on this server. Yard records that a shell was opened and closed, never what was typed.</p>
    </Page>
  );
}
