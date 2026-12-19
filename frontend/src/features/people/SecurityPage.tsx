/**
 * @file SecurityPage.tsx
 * @description Sign-in and security, from Frameer's settings kit: who can sign in as statistics (admins with an authenticator, members with two-step, sessions open now), each admin's authenticator with a way to make a new key for one, and how Yard protects sign-in (a second factor for every admin, limited attempts, and shares kept on the home network because SMB cannot do 2FA).
 * Used by: the /people/security route.
 */
import { useEffect, useState } from 'react';
import { Group, ROW_BUTTON, Row, StatTile, StatTiles, StatsGroup } from '@frameer/settings';
import { requestErrorMessage, type Authenticator, type Person } from '@/api';
import { usePeopleStore } from '@/stores/peopleStore';
import { useSessionsStore } from '@/stores/sessionsStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { AuthenticatorDialog } from './AuthenticatorDialog';
import { PersonTile } from './PersonTile';
import { useYardHost } from '@/features/network/domainName';

const LONG = 'whitespace-normal';

export function SecurityPage() {
  const yardHost = useYardHost();
  const { people, loaded, error, load, resetAuthenticator } = usePeopleStore();
  const sessions = useSessionsStore((s) => (s.loaded ? s.sessions : null));
  const [shown, setShown] = useState<{ person: Person; authenticator: Authenticator } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const admins = people.filter((p) => p.role === 'admin');
  const members = people.filter((p) => p.role !== 'admin');

  useEffect(() => {
    void load();
    if (!useSessionsStore.getState().loaded) void useSessionsStore.getState().load();
  }, [load]);

  const renew = async (person: Person) => {
    setProblem(null);
    try {
      setShown({ person, authenticator: await resetAuthenticator(person.id) });
    } catch (reason) {
      setProblem(requestErrorMessage(reason, 'Yard could not make a new authenticator key.'));
    }
  };

  return (
    <SettingsPage page={settingsPage('security')} testId="security-page">
      <ErrorLine message={error ?? problem} />
      <StatsGroup title="At a glance" testId="security-stats">
        <StatTiles columns={3} label="Sign-in at a glance">
          <StatTile line="shield" label="Admins" value={loaded ? String(admins.length) : '…'} hint={loaded ? `${admins.filter((p) => p.totp).length} with an authenticator` : undefined} testId="stat-admins" />
          <StatTile line="people" label="Members" value={loaded ? String(members.length) : '…'} hint={loaded ? `${members.filter((p) => p.totp).length} with two-step` : undefined} testId="stat-members" />
          <StatTile line="monitor" label="Your sessions" value={sessions ? String(sessions.length) : '…'} hint={sessions ? `${sessions.filter((s) => s.gate).length} from the internet` : undefined} testId="stat-sessions" />
        </StatTiles>
      </StatsGroup>
      <Group title="Authenticators" foot="A new key replaces the old one and signs that admin out everywhere. Lost every admin’s device? Run reset-admin on the server." testId="authenticators">
        {loaded && admins.length === 0 ? <Row line="people" label="No admins to show" /> : null}
        {admins.map((person) => (
          <Row
            key={person.id}
            lead={<PersonTile person={person} />}
            label={person.name}
            hint={person.totp ? 'Authenticator is on' : 'No authenticator: can’t sign in'}
            control={
              <button type="button" className={ROW_BUTTON} aria-label={`New key for ${person.name}`} onClick={() => void renew(person)}>
                New key
              </button>
            }
            testId={`authenticator-${person.id}`}
          />
        ))}
      </Group>
      <Group title="How sign-in is protected">
        <Row line="lock" label="Limited attempts" hint={<span className={LONG}>Sign-in is limited to 10 attempts a minute per address, and a wrong answer never says which part was wrong.</span>} />
        <Row line="key" label="Codes work once" hint={<span className={LONG}>A code from the authenticator can be used once.</span>} />
        <Row line="globe" label="Not on the internet" hint={<span className={LONG}>Yard itself is never reachable from the internet, and opens over HTTPS only.</span>} />
        <Row line="shared" label="Shares stay at home" hint={<span className={LONG}>Shares can’t use a second factor (SMB has none), which is why they stay on the home network and the tailnet.</span>} />
        <Row line="user" label="Share passwords" hint={<span className={LONG}>People who only use shares can change their own password at {yardHost}/password, from the home network or the tailnet.</span>} />
      </Group>
      {shown ? <AuthenticatorDialog person={shown.person} authenticator={shown.authenticator} onClose={() => setShown(null)} /> : null}
    </SettingsPage>
  );
}
