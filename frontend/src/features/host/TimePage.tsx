/**
 * @file TimePage.tsx
 * @description Time and language, from Frameer's settings kit: the server's host name and display name (typed text, each saved on its own with Save), its time zone and language (selects that save as they are picked) and network time (a switch). The server checks each change, so a name or zone the host would refuse is shown as the server's words under the field and nothing changes. A new host name also changes the `.local` name people use to reach the server, which the row says before it is opened.
 * Used by: the /host/time route.
 */
import { useEffect } from 'react';
import { Group, Note, SelectRow, SwitchRow, TextRow } from '@frameer/settings';
import type { HostSystemPatch } from '@/api';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { useUnsavedText } from '@/ui/settings/unsaved';

/** Saves typed text; a refusal is thrown, so the row stays open and says why under its field (not again at the top). */
async function saveText(patch: HostSystemPatch): Promise<void> {
  const ok = await useHostSystemStore.getState().saveSystem(patch);
  if (ok) return;
  const problem = useHostSystemStore.getState().saveError;
  useHostSystemStore.setState({ saveError: null });
  throw new Error(problem ?? 'Yard could not save this.');
}

function ntpHint(ntp: { available: boolean; enabled: boolean; synchronized: boolean }): string {
  if (!ntp.available) return 'No time service is installed on this server.';
  if (!ntp.enabled) return 'Off. The clock may drift.';
  return ntp.synchronized ? 'On, and the clock is in sync.' : 'On, waiting to sync.';
}

export function TimePage() {
  const { system, error, saveError, loadSystem, saveSystem } = useHostSystemStore();
  const domain = useHomeDomainStore((s) => (s.status?.configured ? s.status.domain : ''));
  useEffect(() => {
    void loadSystem();
  }, [loadSystem]);
  const both = (name: string) => (domain ? `${name}.local and ${name}.${domain}` : `${name}.local`);

  return (
    <SettingsPage page={settingsPage('time')} testId="time-page">
      <ErrorLine message={error ?? saveError} />
      {system?.warning ? <Note role="status">The change was saved, but: {system.warning}</Note> : null}
      {!system ? (
        error ? null : <Note role="status">Reading the settings…</Note>
      ) : (
        <>
          <Group title="Name">
            <TextRow
              line="server"
              label="Host name"
              hint={`People reach this server as ${both(system.hostname)}. A new name changes that.`}
              value={system.hostname}
              autoComplete="off"
              onSave={(hostname) => saveText({ hostname })}
              useUnsaved={useUnsavedText}
              dirtyKey="time-hostname"
              testId="row-hostname"
            />
            <TextRow line="tag" label="Display name" hint="What Yard calls the server." value={system.prettyName} autoComplete="off" onSave={(prettyName) => saveText({ prettyName })} useUnsaved={useUnsavedText} dirtyKey="time-pretty" allowEmpty testId="row-pretty" />
          </Group>
          <Group title="Time">
            <SelectRow line="globe" label="Time zone" value={system.timezone} options={system.timezones.map((zone) => ({ value: zone, label: zone }))} onChange={(timezone) => void saveSystem({ timezone })} testId="row-timezone" />
            <SwitchRow line="timer" label="Set the clock from the internet" hint={ntpHint(system.ntp)} on={system.ntp.enabled} disabled={!system.ntp.available} onChange={(ntp) => void saveSystem({ ntp })} testId="row-ntp" />
          </Group>
          <Group title="Language" foot="Only languages already generated on this server are listed.">
            <SelectRow line="text" label="Language" value={system.locale} options={system.locales.map((locale) => ({ value: locale, label: locale }))} onChange={(locale) => void saveSystem({ locale })} testId="row-locale" />
          </Group>
        </>
      )}
    </SettingsPage>
  );
}
