/**
 * @file ServicesPage.tsx
 * @description Services, from Frameer's settings kit: how many of the services Yard relies on are running, then each as a row with what it is for, its state (a word with its dot) and a Restart. There is no start or stop, because stopping ssh or Docker from a browser could lock the person out. Restarting Docker restarts every app, so it asks first and says so.
 * Used by: the /host/services route.
 */
import { useEffect, useState } from 'react';
import { Group, Note, StatTile, StatTiles, StatsGroup, StatusRow } from '@frameer/settings';
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import type { HostService } from '@/api';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { settingsPage } from '@/shell/settingsPages';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';

function serviceState(service: Pick<HostService, 'state'>): { tone: StatusTone; word: string } {
  if (service.state === 'active') return { tone: 'ok', word: 'Running' };
  if (service.state === 'failed') return { tone: 'bad', word: 'Failed' };
  if (service.state === 'activating') return { tone: 'quiet', word: 'Starting' };
  return { tone: 'quiet', word: 'Stopped' };
}

export function ServicesPage() {
  const { services, error, loadServices, restartService } = useHostSystemStore();
  const [asking, setAsking] = useState<HostService | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  useEffect(() => {
    void loadServices();
  }, [loadServices]);

  const restart = async (service: HostService) => {
    setBusy(service.unit);
    setProblem(null);
    const failed = await restartService(service.unit, Boolean(service.restartWarning));
    setProblem(failed);
    setBusy(null);
    setAsking(null);
    void loadServices();
  };
  const running = services?.filter((s) => s.state === 'active').length ?? 0;
  const failed = services?.filter((s) => s.state === 'failed').length ?? 0;

  return (
    <SettingsPage page={settingsPage('services')} testId="services-page">
      <ErrorLine message={error ?? problem} />
      {!services ? (
        error ? null : <Note role="status">Reading the services…</Note>
      ) : (
        <>
          <StatsGroup title="At a glance" testId="services-stats">
            <StatTiles columns={3} label="Services at a glance">
              <StatTile line="check" label="Running" value={`${running} of ${services.length}`} testId="stat-running" />
              <StatTile line="warning" label="Failed" value={String(failed)} hint={failed > 0 ? 'Restart it, or read its log' : 'None'} testId="stat-failed" />
              <StatTile line="play" label="Start with the server" value={String(services.filter((s) => s.enabled).length)} testId="stat-enabled" />
            </StatTiles>
          </StatsGroup>
          <Group title="Services" foot="Stopping a service from a browser could lock you out, so Yard only restarts them.">
            {services.map((service) => {
              const state = serviceState(service);
              return (
                <StatusRow
                  key={service.unit}
                  line="server"
                  label={service.name}
                  hint={service.purpose}
                  tone={state.tone}
                  status={busy === service.unit ? 'Restarting…' : state.word}
                  action="Restart"
                  actionName={`Restart ${service.name}`}
                  actionBusy={busy !== null}
                  onAction={() => (service.restartWarning ? setAsking(service) : void restart(service))}
                  testId={`service-${service.unit}`}
                />
              );
            })}
          </Group>
        </>
      )}
      {asking ? (
        <Dialog
          title={`Restart ${asking.name}`}
          onClose={() => setAsking(null)}
          footer={
            <>
              <button type="button" className={OUTLINE_BUTTON} onClick={() => setAsking(null)} data-autofocus>
                Cancel
              </button>
              <button type="button" className={CORAL_BUTTON} disabled={busy !== null} onClick={() => void restart(asking)}>
                Restart {asking.name}
              </button>
            </>
          }
        >
          <p className="pb-2 pt-1 text-[13.5px] text-[var(--ink)]">{asking.restartWarning}</p>
        </Dialog>
      ) : null}
    </SettingsPage>
  );
}
