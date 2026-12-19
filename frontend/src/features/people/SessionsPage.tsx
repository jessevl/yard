/**
 * @file SessionsPage.tsx
 * @description Sessions, from Frameer's settings kit: how many places the signed-in admin is signed in (and how many from the internet), then each as a row with its browser, address, when it started and was last used and a Sign out, with "Sign out the others" beside the group's heading.
 * Used by: the /people/sessions route.
 */
import { useEffect } from 'react';
import { Group, ROW_BUTTON, Row, StatTile, StatTiles, StatsGroup } from '@frameer/settings';
import { formatDateTime, formatWhen } from '@/lib/format';
import { useSessionsStore } from '@/stores/sessionsStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { browserName } from './browserName';

export function SessionsPage() {
  const { sessions, loaded, error, load, revoke, revokeOthers } = useSessionsStore();
  useEffect(() => {
    void load();
  }, [load]);
  const others = sessions.filter((s) => !s.current);
  const lastOther = others.map((s) => s.lastSeen).sort().at(-1);

  return (
    <SettingsPage page={settingsPage('sessions')} testId="sessions-page">
      <ErrorLine message={error} />
      <StatsGroup title="At a glance" testId="sessions-stats">
        <StatTiles columns={3} label="Sessions at a glance">
          <StatTile line="monitor" label="Signed in" value={loaded ? String(sessions.length) : '…'} hint={loaded ? `${others.length} besides this one` : undefined} testId="stat-signed-in" />
          <StatTile line="globe" label="From the internet" value={loaded ? String(sessions.filter((s) => s.gate).length) : '…'} testId="stat-gate" />
          <StatTile line="recent" label="Another one used" value={lastOther ? formatWhen(lastOther) : loaded ? 'Never' : '…'} testId="stat-last" />
        </StatTiles>
      </StatsGroup>
      <Group
        title="Sessions"
        foot="Sign a session out and its next request is refused."
        action={
          <button type="button" className={ROW_BUTTON} disabled={others.length === 0} onClick={() => void revokeOthers()}>
            Sign out the others
          </button>
        }
      >
        {loaded && sessions.length === 0 ? <Row line="monitor" label="No sessions" /> : null}
        {sessions.map((s) => (
          <Row
            key={s.id}
            line={s.current ? 'check' : 'monitor'}
            label={browserName(s.userAgent)}
            hint={<span className="whitespace-normal">{[s.current ? 'This browser' : '', s.gate ? 'From the internet' : '', s.ip || 'Unknown address', `signed in ${formatDateTime(s.created)}`, `last used ${formatDateTime(s.lastSeen)}`].filter(Boolean).join(' · ')}</span>}
            control={
              s.current ? undefined : (
                <button type="button" className={ROW_BUTTON} aria-label={`Sign out the session from ${s.ip || 'an unknown address'}`} onClick={() => void revoke(s.id)}>
                  Sign out
                </button>
              )
            }
            testId={`session-${s.id}`}
          />
        ))}
      </Group>
    </SettingsPage>
  );
}
