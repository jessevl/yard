/**
 * @file PowerPage.tsx
 * @description Power, from Frameer's settings kit: what a restart now would cut off (running jobs) and the apps still waiting to be started again; the scheduled restart (a switch, then the time and the weekdays, each saved as it is changed); and, last, the danger zone: restart or shut down the server cleanly (apps stop in order, and start again after a restart), each opening in place to ask for the server's name typed in full. Following the job survives the server going away.
 * Used by: the /host/power route.
 */
import { useEffect, useState } from 'react';
import { DangerRow, DangerZone, Group, Row, StatusRow, SwitchRow } from '@frameer/settings';
import { getHostPower, powerAction, requestErrorMessage, statusOf, type PowerSchedule } from '@/api';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { DaysRow, TimeRow, TypedConfirm } from '@/ui/settings/parts';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { HostJobDialog, type DialogRun } from './HostJobDialog';

const DAY_WORDS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

function scheduleWords(schedule: PowerSchedule): string {
  if (!schedule.enabled) return 'Off.';
  const days = schedule.days.length === 0 || schedule.days.length === 7 ? 'every day' : schedule.days.map((d) => DAY_WORDS[d]).join(', ');
  return `At ${schedule.time}, ${days}.`;
}

function ScheduleGroup({ schedule }: { schedule: PowerSchedule }) {
  const saveSchedule = useHostSystemStore((s) => s.saveSchedule);
  const save = (patch: Partial<Pick<PowerSchedule, 'enabled' | 'time' | 'days'>>) => void saveSchedule({ enabled: schedule.enabled, time: schedule.time || '04:00', days: schedule.days, ...patch });
  return (
    <Group title="Scheduled restart" foot="A clean restart: apps stop in order and start again. It waits while a job runs and gives up for the day after two hours." testId="power-schedule">
      <SwitchRow line="refresh" label="Restart the server on a schedule" hint={scheduleWords(schedule)} on={schedule.enabled} onChange={(enabled) => save({ enabled })} testId="row-schedule" />
      {schedule.enabled ? (
        <>
          <TimeRow line="timer" label="At" hint="In the server’s time zone." value={schedule.time || '04:00'} onChange={(time) => save({ time })} testId="row-schedule-time" />
          <DaysRow line="calendarrange" label="On" hint={schedule.days.length === 0 ? 'Every day.' : 'Only on the days chosen.'} days={schedule.days} onChange={(days) => save({ days })} testId="row-schedule-days" />
        </>
      ) : null}
    </Group>
  );
}

export function PowerPage() {
  const { power, system, error, saveError, loadPower, loadSystem } = useHostSystemStore();
  const [run, setRun] = useState<DialogRun | null>(null);
  const [offline, setOffline] = useState(false);
  const [open, setOpen] = useState<'restart' | 'shutdown' | null>(null);

  useEffect(() => {
    void loadPower();
    void loadSystem();
  }, [loadPower, loadSystem]);

  // After a restart or shut down is accepted the server goes away: keep asking, so the dialog can say so.
  useEffect(() => {
    if (!run) return;
    const timer = setInterval(() => {
      getHostPower().then(
        () => setOffline(false),
        (e: unknown) => setOffline([0, 502, 503, 504].includes(statusOf(e))),
      );
    }, 3000);
    return () => clearInterval(timer);
  }, [run]);

  const word = system?.hostname ?? '';
  const act = (action: 'restart' | 'shutdown') => async (typed: string): Promise<string | null> => {
    try {
      const started = await powerAction(action, typed);
      setRun({ kind: action, jobId: started.jobId });
      setOpen(null);
      return null;
    } catch (e) {
      return requestErrorMessage(e, 'Yard could not start this.');
    }
  };
  const busy = power?.busy ?? [];
  const still = busy.length > 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">Still running: {busy.join(', ')}.</p> : undefined;

  return (
    <SettingsPage page={settingsPage('power')} testId="power-page">
      <ErrorLine message={error} />
      <Group title="Now">
        <Row line="activity" label="Running now" hint={busy.length > 0 ? `Cut off by a restart: ${busy.join(', ')}. Yard refuses while a backup or update runs.` : 'Nothing else is running.'} testId="power-busy" />
        {power?.pending ? (
          <StatusRow
            line="allboards"
            label="Apps waiting to start again"
            hint={`${power.pending.containers.length} ${power.pending.containers.length === 1 ? 'container' : 'containers'} stopped for a ${power.pending.action === 'shutdown' ? 'shut down' : 'restart'} will start the next time Yard comes up.`}
            tone="warn"
            status="Waiting"
            testId="power-pending"
          />
        ) : null}
      </Group>
      {power ? <ScheduleGroup schedule={power.schedule} /> : null}
      <ErrorLine message={saveError} />
      <DangerZone title="Restart or shut down" foot="Apps stop in order first, and start again after a restart." testId="power-danger">
        <DangerRow line="refresh" label="Restart the server" hint="Apps and shares are away for a few minutes." open={open === 'restart'} onOpenChange={(next) => setOpen(next ? 'restart' : null)} testId="row-restart">
          <TypedConfirm word={word} ignoreCase confirmLabel="Restart the server" busyLabel="Starting…" consequence="Yard stops your apps one by one and restarts the server. Shares and apps are unreachable for a few minutes, then the apps start again by themselves." after={still} onConfirm={act('restart')} />
        </DangerRow>
        <DangerRow line="power" label="Shut down" hint="You switch it on again yourself." open={open === 'shutdown'} onOpenChange={(next) => setOpen(next ? 'shutdown' : null)} testId="row-shutdown">
          <TypedConfirm word={word} ignoreCase confirmLabel="Shut down" busyLabel="Starting…" consequence="Yard stops your apps one by one and powers the server off. You will have to switch it on again yourself; apps start again after that." after={still} onConfirm={act('shutdown')} />
        </DangerRow>
      </DangerZone>
      {run ? <HostJobDialog run={run} offline={offline} onClose={() => setRun(null)} /> : null}
    </SettingsPage>
  );
}
