/**
 * @file HostUpdatesPage.tsx
 * @description Updates, in Frameer's settings kit's page frame (the stage's width): statistics (waiting, restart after, last check) with Check now and Install beside their heading, the restart row while one is needed, the Automatic group, Yard's own version and update, what apt would update (security first, grouped), Check now (the host's packages and Yard's own release together) and Install, which opens the install steps (when, restart, come back) and then streams its log, whether the server needs a restart (typed word), automatic security updates, the Docker engine update, and the install plan in the side panel. While a host job or a Docker update runs the page keeps reading, and keeps trying when Yard goes away (a Docker update or a restart stops it) until it is back.
 * Used by: the /host route.
 */
import { useEffect, useState } from 'react';
import { AlertTriangle, RefreshCw } from '@/icons/chrome';
import { formatWhen } from '@/lib/format';
import { PanelContent } from '@frameer/shell/StageParts';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useHostStore } from '@/stores/hostStore';
import { useUIStore } from '@/stores/uiStore';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { Banner, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Note, StatsGroup } from '@frameer/settings';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { DockerUpdateCard } from './DockerUpdateCard';
import { HostJobDialog } from './HostJobDialog';
import { InstallPlanPanel } from './InstallPlanPanel';
import { PackageTable } from './PackageTable';
import { RestartDialog } from './RestartDialog';
import { InstallDialog } from './InstallDialog';
import { AutomaticGroup, RestartRow, UpdatesTiles } from './HostTiles';
import { YardTile } from './YardTile';

const POLL_MS = 3000;

export function HostUpdatesPage() {
  const { data, error, actionError, offline, run } = useHostUpdatesStore();
  const setPanelOpen = useUIStore((s) => s.setSidePanelOpen);
  const [restarting, setRestarting] = useState(false);
  const [installing, setInstalling] = useState(false);
  const os = useHostStore((s) => s.summary?.os ?? '');
  const store = useHostUpdatesStore.getState();
  const yardChecking = useYardUpdateStore((s) => s.checking);
  const yardUpdating = useYardUpdateStore((s) => s.updating);

  useEffect(() => {
    void useHostUpdatesStore.getState().load();
    if (!useHostStore.getState().summary) void useHostStore.getState().load();
  }, []);

  const dockerRunning = data?.docker.last?.status === 'running';
  const polling = offline || Boolean(run) || Boolean(data?.busy) || dockerRunning;
  useEffect(() => {
    if (!polling) return;
    const timer = setInterval(() => {
      const s = useHostUpdatesStore.getState();
      void (s.offline || s.run || s.data?.busy ? s.load() : s.loadDocker());
    }, POLL_MS);
    return () => clearInterval(timer);
  }, [polling]);

  if (!data) {
    return (
      <SettingsPage page={settingsPage('host')} wide testId="host-updates-page">
        <Note role="status">{offline ? 'Yard is not answering. Trying again…' : 'Reading the updates…'}</Note>
        <ErrorLine message={error} />
      </SettingsPage>
    );
  }

  const { counts, settings, restart } = data;
  const busy = data.busy || Boolean(run) || dockerRunning;
  const checked = data.checkedAt ? `checked ${formatWhen(data.checkedAt)}` : 'not checked yet';
  const kernel = restart.kernel.running ? `kernel ${restart.kernel.running}` : '';

  return (
    <SettingsPage page={settingsPage('host')} wide testId="host-updates-page">
      <ErrorLine message={error ?? actionError} />
      {offline ? (
        <Banner tone="info" icon={<RefreshCw className="h-4 w-4 animate-spin" aria-hidden="true" />} title="Yard is not answering" label="Connection">
          It may be restarting. This page keeps trying and carries on when Yard is back.
        </Banner>
      ) : null}
      {data.checkError ? (
        <Banner tone="warn" icon={<AlertTriangle className="h-4 w-4" aria-hidden="true" />} title="The last check failed" label="Check failed">
          {data.checkError} The list below is from the check before.
        </Banner>
      ) : null}
      {data.busy && !run ? <p className="text-[12.5px] text-[var(--ink-2)]">Another host update task is running. Buttons come back when it ends.</p> : null}

      <StatsGroup
        title="Waiting"
        foot={[os, checked, kernel].filter(Boolean).join(' · ')}
        action={
          <span className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              className={OUTLINE_BUTTON}
              disabled={busy || yardChecking}
              onClick={() => {
                void store.start('check');
                if (!yardUpdating) void useYardUpdateStore.getState().check();
              }}
            >
              <RefreshCw className={`h-3.5 w-3.5 ${yardChecking ? 'animate-spin' : ''}`} aria-hidden="true" />
              Check now
            </button>
            <button type="button" className={CORAL_BUTTON} disabled={busy || counts.total === 0} onClick={() => setInstalling(true)}>
              {counts.total === 0 ? 'Nothing to install' : `Install ${counts.total} ${counts.total === 1 ? 'update' : 'updates'}…`}
            </button>
          </span>
        }
        testId="updates-stats"
      >
        <UpdatesTiles data={data} />
      </StatsGroup>
      <RestartRow restart={restart} busy={busy} onRestart={() => setRestarting(true)} />
      <AutomaticGroup data={data} onChange={(unattended) => void store.saveSettings({ unattended })} onPlan={() => setPanelOpen(true)} />
      <YardTile />

      {data.packages.length > 0 ? (
        <PackageTable packages={data.packages} removals={data.removals} restartReasons={restart.reasons} />
      ) : (
        <p className="text-[13.5px] text-[var(--ink-2)]">{data.checkedAt ? 'The server is up to date.' : 'Choose Check now to look for updates.'}</p>
      )}

      <DockerUpdateCard docker={data.docker} offline={offline} blocked={busy} onStart={() => store.start('docker')} />

      <PanelContent title="Install plan">
        <InstallPlanPanel settings={settings} />
      </PanelContent>

      {installing && !run ? <InstallDialog data={data} onClose={() => setInstalling(false)} /> : null}
      {run ? <HostJobDialog run={run} offline={offline} restartNeeded={restart.required} onClose={() => store.closeRun()} /> : null}
      {restarting && !run ? <RestartDialog reasons={restart.reasons} onClose={() => setRestarting(false)} /> : null}
    </SettingsPage>
  );
}
