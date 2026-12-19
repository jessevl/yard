/**
 * @file AccountPage.tsx
 * @description Your account, from Frameer's settings kit: the page every signed-in person has, and the only Yard screen a member sees. Your details (name and e-mail, typed text saved on its own), your password (with the current one) and two-step sign-in (a member may turn it on or off; an admin always has it), your apps (the app switcher's list) and your shares, each with how to connect from Windows and macOS. Admins reach it from the account menu and the People pane; members land on it.
 * Used by: the /account route and the member shell.
 */
import { useEffect, useState } from 'react';
import { Group, Note, Row, TextRow } from '@frameer/settings';
import { getAccount, getMyShares, getSuiteSwitcher, patchAccount, requestErrorMessage, type Account, type MyShares } from '@/api';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { SuiteAppsList } from '@frameer/shell/AppSwitcher';
import { useSuiteApps } from '@frameer/shell/suiteApps';
import { emailProblem } from '@/features/people/peopleText';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { useUnsavedText } from '@/ui/settings/unsaved';
import { PasswordRow, TwoStepRow } from './AccountRows';
import { MyShareList } from './MyShareList';

/** `standalone`: there is no shell with a large title (a member's page), so the title shows on a phone too. */
export function AccountPage({ standalone = false }: { standalone?: boolean }) {
  const mobile = useIsMobile();
  const [account, setAccount] = useState<Account | null>(null);
  const [shares, setShares] = useState<MyShares | null>(null);
  const [error, setError] = useState<string | null>(null);
  const apps = useSuiteApps(getSuiteSwitcher);

  useEffect(() => {
    getAccount().then(setAccount, (reason) => setError(requestErrorMessage(reason, 'Yard could not read your account.')));
    getMyShares().then(setShares, () => setShares(null));
  }, []);

  const save = async (change: { name?: string; email?: string }, fallback: string) => {
    try {
      setAccount(await patchAccount(change));
    } catch (reason) {
      throw new Error(requestErrorMessage(reason, fallback), { cause: reason });
    }
  };

  return (
    <SettingsPage page={settingsPage('account')} testId="account-page">
      {standalone && mobile ? <div aria-hidden="true" className="-mt-2 text-[22px] font-bold leading-7 tracking-[-0.02em] text-[var(--ink)]">Your account</div> : null}
      <ErrorLine message={error} />
      {!account ? (
        error ? null : <Note role="status">Reading your account…</Note>
      ) : (
        <>
          <Group title="You" foot={`${account.role === 'admin' ? (account.owner ? 'Owner' : 'Admin') : 'Member'} · signed in as ${account.signInName}`}>
            <TextRow line="user" label="Name" value={account.name} maxLength={64} onSave={(name) => save({ name }, 'Yard could not save your name.')} useUnsaved={useUnsavedText} dirtyKey="account-name" testId="row-name" />
            <TextRow
              line="mail"
              label="E-mail"
              hint="Apps on this server know you by it. You can sign in with it."
              type="email"
              value={account.email}
              validate={(text) => emailProblem(text) || null}
              onSave={(email) => save({ email }, 'Yard could not save your e-mail.')}
              useUnsaved={useUnsavedText}
              dirtyKey="account-email"
              testId="row-email"
            />
          </Group>
          <Group title="Sign-in">
            <PasswordRow onSaved={setAccount} />
            <TwoStepRow account={account} onChanged={setAccount} />
          </Group>
          <Group title="Your apps" foot="Open them from here.">
            {apps.some((a) => a.app !== 'yard') ? (
              <div className="px-2 py-2">
                <SuiteAppsList current="yard" apps={apps} heading="Apps on this server" />
              </div>
            ) : (
              <Row line="allboards" label="No apps to open yet" hint="When an admin gives you one, it shows here." />
            )}
          </Group>
          <MyShareList data={shares} />
        </>
      )}
    </SettingsPage>
  );
}
