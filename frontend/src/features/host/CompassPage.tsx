/**
 * @file CompassPage.tsx
 * @description Host › Compass: the local AI companion for the apps. Its settings are Frameer's settings kit's (the page frame at the stage's width, groups of rows, switches, the danger zone); below them is its insight. One switch turns it on (off until the owner does); then the page shows where it is (starting, getting its models, ready, not running), what it runs on, its version and uptime, and, once Compass answers, what it uses and does: tiles and charts over a range (CPU and memory per process, the card, requests, latency, the queue), a table per function and per app over a window, the processes with their memory split, the card's readings, each model with its download, the disk split, and the version with its updates and release notes. The installed suite apps keep their own switch. While Compass's own image downloads, a card under the switch says how far it is. A failed start is said in plain words next to Start again; an app whose compose file could not be connected says why. A graphics card that is not used yet has a row with its state and the one thing to do about it (graphics/). It reads the status every 2 s while something moves (30 s otherwise), the insight every 10 s and the history every minute.
 * Used by: the /host/compass route.
 */
import { useEffect } from 'react';
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import type { CompassApp, CompassInsight, CompassLoading, CompassStatus, MetricsRange } from '@/api';
import { LineIcon } from '@/icons/LineIcon';
import { formatUptime, formatWhen } from '@/lib/format';
import { useNarrowWindow } from '@/lib/useNarrowWindow';
import { Group, Row, StatusRow, Switch, SwitchRow } from '@frameer/settings';
import { settingsPage } from '@/shell/settingsPages';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { useCompassInsightStore } from '@/stores/compassInsightStore';
import { isMoving, useCompassStore } from '@/stores/compassStore';
import { Card, CardHeader } from '@/ui/Card';
import { AppIcon, Segmented } from '@/ui/controls';
import { Meter } from '@/ui/Meter';
import { ErrorLine } from '@/ui/Page';
import { CompassAppsUsage, CompassFunctions } from './compass/CompassFunctions';
import { CompassDownloadCard } from './compass/CompassDownloadCard';
import { CompassModels, CompassStorage } from './compass/CompassModels';
import { CompassCharts, CompassTiles } from './compass/CompassOverview';
import { CompassCard, CompassProcesses } from './compass/CompassProcesses';
import { CompassRemove, CompassUpdates } from './compass/CompassUpdates';
import { FEATURE } from './compass/compassText';
import { GraphicsDialogs, GraphicsNote, GraphicsRow } from './graphics/GraphicsParts';
import { needsWords } from './graphics/graphicsText';
import { useGraphics } from './graphics/useGraphics';

const RANGES: { value: MetricsRange; label: string }[] = [
  { value: '1h', label: '1h' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: '30d', label: '30d' },
];
const STAGE: Record<string, string> = { download: 'Downloading', verify: 'Checking', load: 'Loading' };

const STATE: Record<CompassStatus['state'], { tone: StatusTone; word: string }> = {
  off: { tone: 'quiet', word: 'Off' },
  starting: { tone: 'quiet', word: 'Starting' },
  loading: { tone: 'quiet', word: 'Getting its models' },
  ready: { tone: 'ok', word: 'Ready' },
  stopped: { tone: 'bad', word: 'Not running' },
};

/** The state while the first image is on its way: nothing of Compass runs yet. */
const DOWNLOADING: { tone: StatusTone; word: string } = { tone: 'quiet', word: 'Downloading' };

/** The first start downloads this much (compass README). */
const FIRST_DOWNLOAD = '4.8 GB';

function RunsOn({ status, insight }: { status: CompassStatus; insight: CompassInsight | null }) {
  const card = status.gpu.usable;
  return (
    <span className="inline-flex items-center gap-1.5 text-[13px] text-[var(--ink-2)]" data-testid="compass-device">
      <LineIcon name="cpu" size={15} />
      {card ? `Runs on the ${status.gpu.name ?? 'graphics card'}` : 'Runs on the processor'}
      {insight?.available && !card && insight.cpus ? `, ${insight.cpus} threads` : ''}
    </span>
  );
}

function LoadingRow({ item }: { item: CompassLoading }) {
  const label = FEATURE[item.name] ?? item.name;
  const measured = item.stage !== 'load';
  const pct = Math.round(item.progress * 100);
  return (
    <li className="grid grid-cols-[minmax(0,9rem)_1fr_auto] items-center gap-3 text-[13px] max-[480px]:grid-cols-[1fr_auto]">
      <span className="min-w-0 truncate text-[var(--ink)]">{label}</span>
      <span className="max-[480px]:order-last max-[480px]:col-span-2">
        <Meter progress percent={measured ? pct : 100} label={`${label}: ${STAGE[item.stage] ?? item.stage}${measured ? `, ${pct} percent` : ''}`} />
      </span>
      <span className="text-right tabular-nums text-[var(--ink-2)]">
        {STAGE[item.stage] ?? item.stage}
        {measured ? ` ${pct}%` : '…'}
      </span>
    </li>
  );
}

function appLine(app: CompassApp, on: boolean): string {
  if (!on) return 'Connects when Compass is on';
  if (!app.on) return 'Off: no AI features';
  if (app.problem) return `Not connected. ${app.problem}`;
  if (!app.connected) return 'Connecting…';
  return app.lastUsed ? `Connected · last asked ${formatWhen(app.lastUsed)}` : 'Connected';
}

function AppRow({ app, on }: { app: CompassApp; on: boolean }) {
  const { setApp, busy } = useCompassStore();
  return (
    <Row
      lead={<AppIcon initials={app.name.slice(0, 1)} hue="gray" size="md" app={{ slug: app.id }} />}
      label={app.name}
      hint={appLine(app, on)}
      control={<Switch on={app.on} label={app.name} disabled={busy !== null} onChange={(v) => void setApp(app.id, v)} />}
      testId={`compass-app-${app.id}`}
    />
  );
}

export function CompassPage() {
  const { status, error, busy, load, setOn, check, update, remove } = useCompassStore();
  const { insight, history, trends, range, window, setRange, setWindow, loadInsight, loadHistory, error: insightError } = useCompassInsightStore();
  const graphics = useGraphics();
  const moving = isMoving(status);
  const phone = useNarrowWindow(768);
  const running = status?.on === true && status.state !== 'off' && status.state !== 'stopped';

  useEffect(() => {
    void load();
    const timer = setInterval(() => void load(), moving ? 2000 : 30000);
    return () => clearInterval(timer);
  }, [load, moving]);

  // What Compass does: the live read every 10 s and the history every minute, while it runs.
  useEffect(() => {
    if (!running) return;
    void loadInsight();
    void loadHistory();
    const live = setInterval(() => void loadInsight(), 10_000);
    const hist = setInterval(() => void loadHistory(), 60_000);
    return () => {
      clearInterval(live);
      clearInterval(hist);
    };
  }, [running, loadInsight, loadHistory]);
  const shown = running && insight?.available ? insight : null;

  const on = status?.on ?? false;
  const state = !status ? null : status.download && status.state === 'starting' ? DOWNLOADING : STATE[status.state];
  const ready = status ? Object.keys(status.models).length : 0;
  const connected = status?.apps.filter((a) => a.on && a.connected).length ?? 0;

  return (
    <SettingsPage page={settingsPage('compass')} wide testId="compass-page">
      <ErrorLine message={error ?? (running ? insightError : null)} />
      {status ? (
        <>
          <Group
            title="Compass"
            action={shown && !phone ? <Segmented label="Chart range" options={RANGES} value={range} onChange={(v) => void setRange(v)} /> : undefined}
            foot={
              (on && status.error && !status.job) || needsWords(graphics) ? (
                <span className="flex flex-col gap-1">
                  {on && status.error && !status.job ? (
                    <span data-testid="compass-error" role="status">
                      {status.error}
                    </span>
                  ) : null}
                  {graphics && needsWords(graphics) ? <GraphicsNote status={graphics} /> : null}
                </span>
              ) : undefined
            }
          >
            <SwitchRow
              line="sparkle"
              label="Compass"
              hint={on ? 'Summaries, search, voice and faces for the apps.' : `Off. The first start downloads its models, about ${FIRST_DOWNLOAD}.`}
              on={on}
              disabled={busy !== null || (!!status.job && status.job.kind !== 'compass.on')}
              onChange={(v) => void setOn(v)}
              testId="row-compass"
            />
            {on && state ? (
              <StatusRow
                line="activity"
                label="Where it is"
                hint={
                  <span className="inline-flex flex-wrap gap-x-3">
                    <RunsOn status={status} insight={shown} />
                    {shown?.version ? <span>Compass {shown.version}</span> : null}
                    {shown?.uptime ? <span>{formatUptime(shown.uptime)}</span> : null}
                    {status.state === 'ready' && status.tasks > 0 ? <span>{status.tasks} small tasks</span> : null}
                  </span>
                }
                tone={state.tone}
                status={state.word}
                action={status.state === 'stopped' && !status.job ? 'Start again' : undefined}
                onAction={() => void setOn(true)}
                testId="compass-state"
              />
            ) : null}
            <GraphicsRow status={graphics} compact={phone} />
          </Group>

          {status.download ? <CompassDownloadCard download={status.download} answers={status.state === 'ready' || status.state === 'loading'} models={status.disk.models > 0 ? null : FIRST_DOWNLOAD} /> : null}

          {shown ? (
            <>
              <CompassTiles insight={shown} history={history} compact={phone} card={status.gpu.present} />
              {phone ? <Segmented label="Chart range" options={RANGES} value={range} onChange={(v) => void setRange(v)} fillOnPhone /> : null}
              <CompassCharts insight={shown} history={history} />
              <CompassFunctions insight={shown} trends={trends} window={window} onWindow={(w) => void setWindow(w)} compact={phone} />
              <CompassAppsUsage insight={shown} window={window} />
              <CompassProcesses insight={shown} history={history} />
              <CompassCard insight={shown} />
              <div className="grid items-start gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,460px),1fr))]">
                <CompassModels insight={shown} />
                <CompassStorage insight={shown} />
              </div>
            </>
          ) : null}

          {!shown && on && status.loading.length > 0 ? (
            <Card label="Models">
              <CardHeader title="Getting ready" meta={`${ready} of ${ready + status.loading.length} ready · each feature appears as soon as its model is`} />
              <ul className="flex flex-col gap-2.5">
                {status.loading.map((item) => (
                  <LoadingRow key={item.name} item={item} />
                ))}
              </ul>
            </Card>
          ) : null}

          <Group title="Apps" foot={on && status.apps.length > 0 ? `${connected} connected` : undefined}>
            {status.apps.length === 0 ? <Row line="allboards" label="No suite apps yet" hint="Harbour, Drift, Lighthouse and Reel use Compass once they are installed." /> : status.apps.map((app) => <AppRow key={app.id} app={app} on={on} />)}
          </Group>

          {status.installed ? (
            <>
              <CompassUpdates status={status} insight={insight} busy={busy !== null} checking={busy === 'check'} onCheck={() => void check().then(loadInsight)} onUpdate={() => void update()} />
              <CompassRemove status={status} busy={busy !== null} onRemove={remove} />
            </>
          ) : null}
        </>
      ) : null}
      <GraphicsDialogs />
    </SettingsPage>
  );
}
