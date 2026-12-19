/**
 * @file ContainerPanel.tsx
 * @description A container's side panel: the actions (start, stop, restart, recreate, shell, remove), the state and health, the image and app it belongs to, ports, networks, data, environment (secrets stay hidden), limits and a day of CPU and memory. Yard's own containers have no actions, and why Remove is off is said in the server's words.
 * Used by: DockerPage, through the stage's side panel slot.
 */
import { useEffect, useState } from 'react';
import { getContainerHistory, getContainerInspect, isFinished, type ContainerAction, type DockerContainerRow, type History } from '@/api';
import { formatBytes, formatDateTime, formatPercent } from '@/lib/format';
import { useJob } from '@/lib/useJob';
import { Box, Database, Folder, Globe, Play, RefreshCw, RotateCcw, Square, Terminal } from '@/icons/chrome';
import { useDockerStore } from '@/stores/dockerStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { Sparkline } from '@/ui/Sparkline';
import { engineStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { RemoveButton } from '@/ui/RemoveButton';
import { BlockedNote, AppLinks, DockerLink, Tag } from './dockerParts';
import { useDetail } from './useDetail';
import { isRunning, portsText, shortId } from './dockerText';

const DOING: Record<ContainerAction, string> = { start: 'Starting', stop: 'Stopping', restart: 'Restarting', recreate: 'Recreating' };

/** What the last action says: working, the failure to dismiss, or nothing. */
function Notice({ row }: { row: DockerContainerRow }) {
  const run = useDockerStore((s) => s.runs[row.id]);
  const { job } = useJob(run?.jobId ?? null);
  const finished = job ? isFinished(job) : false;
  useEffect(() => {
    if (finished) void useDockerStore.getState().refresh('containers');
  }, [finished]);
  if (!run) return null;
  const failed = run.error ?? (job && (job.status === 'failed' || job.status === 'cancelled') ? job.error || 'The job did not finish.' : '');
  return (
    <div className="flex flex-col gap-1.5" data-testid="container-notice">
      {failed ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {failed}
        </p>
      ) : (
        <p role="status" className="text-[13px] text-[var(--ink-2)]">
          {run.jobId && finished ? `${row.name} recreated.` : run.jobId || !run.done ? `${DOING[run.action]} ${row.name}…` : `${row.name}: ${run.action} done.`}
        </p>
      )}
      {failed || finished || run.done ? (
        <button type="button" className="self-start rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => useDockerStore.getState().clearRun(row.id)}>
          Dismiss
        </button>
      ) : null}
    </div>
  );
}

function Actions({ row, onShell, onRemove }: { row: DockerContainerRow; onShell: () => void; onRemove: () => void }) {
  const busy = useDockerStore((s) => s.busy[row.id] ?? false);
  const run = useDockerStore((s) => s.runs[row.id]);
  const { job } = useJob(run?.jobId ?? null);
  const working = busy || Boolean(run?.jobId && !run.error && (!job || !isFinished(job)));
  const go = (action: ContainerAction) => void useDockerStore.getState().act(row.id, action);
  const own = row.system;
  return (
    <div className="flex flex-col gap-2" data-testid="container-actions">
      <div className="flex flex-wrap gap-1.5">
        {isRunning(row.state) ? (
          <>
            <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={own || working} onClick={() => go('restart')}>
              <RotateCcw className="h-4 w-4" aria-hidden="true" />
              Restart
            </button>
            <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={own || working} onClick={() => go('stop')}>
              <Square className="h-4 w-4" aria-hidden="true" />
              Stop
            </button>
          </>
        ) : (
          <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={own || working} onClick={() => go('start')}>
            <Play className="h-4 w-4" aria-hidden="true" />
            Start
          </button>
        )}
      </div>
      <div className="flex flex-wrap gap-1.5">
        {row.managed ? (
          <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={own || working} onClick={() => go('recreate')} title="Recreate this container from the app’s compose file">
            <RefreshCw className="h-4 w-4" aria-hidden="true" />
            Recreate
          </button>
        ) : null}
        <button type="button" className={`${OUTLINE_BUTTON} flex-1`} disabled={own || row.state !== 'running'} onClick={onShell} title={row.state === 'running' ? 'Open a shell in this container' : 'The container is not running'}>
          <Terminal className="h-4 w-4" aria-hidden="true" />
          Shell
        </button>
        <RemoveButton onRemove={onRemove} disabled={!row.removable} describedBy={`blocked-${row.id}`} />
      </div>
      <Notice row={row} />
      {!row.removable ? (
        <div id={`blocked-${row.id}`}>
          <BlockedNote blocked={row.blocked} />
        </div>
      ) : null}
    </div>
  );
}

/** A day of CPU and memory for the container ("view resource history"). */
function Usage({ id, running }: { id: string; running: boolean }) {
  const [history, setHistory] = useState<{ id: string; data: History | null } | null>(null);
  useEffect(() => {
    let live = true;
    getContainerHistory(id, ['cpu', 'mem'], '24h').then(
      (data) => live && setHistory({ id, data }),
      () => live && setHistory({ id, data: null }),
    );
    return () => {
      live = false;
    };
  }, [id]);
  const data = history?.id === id ? history.data : null;
  if (!data) return <PanelNote>{history?.id === id ? 'Yard has no readings for this container yet.' : 'Reading the last day…'}</PanelNote>;
  return (
    <>
      <Sparkline points={data.series.cpu ?? []} label="CPU over the last day" format={(v) => formatPercent(v)} step={data.step} from={data.from} to={data.to} />
      <Sparkline points={data.series.mem ?? []} label="Memory over the last day" format={(v) => formatBytes(v)} step={data.step} from={data.from} to={data.to} tone="ink" />
      <PanelNote>CPU (coral) and memory (grey) over the last day{running ? '' : '; the container is stopped now'}.</PanelNote>
    </>
  );
}

export function ContainerPanel({ row, onShell, onRemove }: { row: DockerContainerRow; onShell: () => void; onRemove: () => void }) {
  const { data: d, error } = useDetail(row.id, () => getContainerInspect(row.id), row.state.length + row.status.length);
  const published = Object.entries(d?.ports ?? {}).flatMap(([port, binds]) => (binds ?? []).map((b) => `${b.HostPort}→${port}`));
  const volumes = (d?.mounts ?? []).filter((m) => m.type === 'volume');
  const binds = (d?.mounts ?? []).filter((m) => m.type === 'bind');
  const limits = d?.limits;

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="container-panel">
      <div className="flex flex-wrap items-center gap-2">
        <StatusChip status={engineStatus(row.state, row.health)} />
        {row.system ? <Tag>Yard</Tag> : null}
        <span className="text-[12.5px] text-[var(--ink-2)]">{row.status}</span>
      </div>
      <Actions row={row} onShell={onShell} onRemove={onRemove} />
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}

      <PanelSection title="Details">
        <Property icon={Box} label="Image">
          {d ? <DockerLink kind="images" to={d.imageId}>{d.image}</DockerLink> : <span className="truncate">{row.image}</span>}
        </Property>
        <Property icon={Folder} label="App">
          {row.system ? <span>Yard itself</span> : <AppLinks slugs={row.app ? [row.app] : []} />}
        </Property>
        <Property icon={Globe} label="Ports">
          <span className="truncate font-mono text-[12px]">{d ? published.join(', ') || 'internal' : portsText(row.ports)}</span>
        </Property>
        {d ? (
          <>
            <Property icon={RotateCcw} label="Restarts">
              <span>
                {d.restartCount} · policy {d.restartPolicy.Name || 'no'}
              </span>
            </Property>
            <Property icon={Box} label="Created">
              {formatDateTime(d.created)}
            </Property>
            {d.state.Status === 'exited' || d.state.Status === 'dead' ? (
              <Property icon={Square} label="Exit code">
                <span>
                  {d.state.ExitCode}
                  {d.state.OOMKilled ? ' · ran out of memory' : ''}
                </span>
              </Property>
            ) : null}
          </>
        ) : null}
      </PanelSection>

      {d ? (
        <>
          <PanelSection title="Command">
            <PanelNote>
              <span className="break-all font-mono text-[12px]">{[...d.entrypoint, ...d.command].join(' ') || 'The image’s default'}</span>
            </PanelNote>
            {d.workingDir || d.user ? (
              <PanelNote>
                {d.workingDir ? `In ${d.workingDir}` : ''}
                {d.workingDir && d.user ? ' · ' : ''}
                {d.user ? `as ${d.user}` : ''}
              </PanelNote>
            ) : null}
          </PanelSection>

          <PanelSection title="Networks">
            {d.networks.length === 0 ? (
              <PanelNote>Network mode {d.networkMode || 'none'}.</PanelNote>
            ) : (
              d.networks.map((n) => (
                <Property key={n.name} icon={Globe} label={n.name}>
                  <span className="flex flex-wrap items-center justify-end gap-x-2">
                    <DockerLink kind="networks" to={n.name}>open</DockerLink>
                    <span className="font-mono text-[12px]">{n.ip || '—'}</span>
                  </span>
                </Property>
              ))
            )}
          </PanelSection>

          <PanelSection title="Data">
            {volumes.length + binds.length === 0 ? <PanelNote>This container keeps nothing in volumes or folders.</PanelNote> : null}
            {volumes.map((m) => (
              <Property key={`v:${m.destination}`} icon={Database} label={m.destination}>
                <DockerLink kind="volumes" to={m.name || m.source}>{m.name ? (m.name.length > 30 ? `${shortId(m.name)}…` : m.name) : 'volume'}</DockerLink>
              </Property>
            ))}
            {binds.map((m) => (
              <Property key={`b:${m.destination}`} icon={Folder} label={m.destination}>
                <span className="truncate font-mono text-[12px]" title={m.source}>
                  {m.source}
                  {m.rw ? '' : ' (read-only)'}
                </span>
              </Property>
            ))}
          </PanelSection>

          <PanelSection title="Environment">
            {d.env.length === 0 ? (
              <PanelNote>No environment variables.</PanelNote>
            ) : (
              <ul className="flex flex-col gap-1 text-[12px]" aria-label="Environment variables">
                {d.env.map((v) => (
                  <li key={v.name} className="flex min-w-0 gap-2 font-mono">
                    <span className="flex-shrink-0 text-[var(--ink-2)]">{v.name}</span>
                    <span className="min-w-0 truncate" title={v.masked ? 'Hidden' : v.value}>
                      {v.masked && !v.value ? 'hidden' : v.value}
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <PanelNote>Passwords, keys and tokens are never shown.</PanelNote>
          </PanelSection>

          {limits && (limits.memBytes || limits.cpus || limits.pids || d.privileged) ? (
            <PanelSection title="Limits">
              {limits.memBytes ? <Property icon={Database} label="Memory">{formatBytes(limits.memBytes)}</Property> : null}
              {limits.cpus ? <Property icon={Box} label="CPUs">{limits.cpus}</Property> : null}
              {limits.pids ? <Property icon={Box} label="Processes">{limits.pids}</Property> : null}
              {d.privileged ? <PanelNote>Runs privileged: it can do almost anything on this server.</PanelNote> : null}
            </PanelSection>
          ) : null}
        </>
      ) : (
        !error && <PanelNote>Reading the details…</PanelNote>
      )}

      <PanelSection title="Last day">
        <Usage id={row.id} running={isRunning(row.state)} />
      </PanelSection>
    </div>
  );
}
