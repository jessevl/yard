/**
 * @file HardwareCards.tsx
 * @description The cards at the top of Hardware: the processor (model, cores and threads, current use, temperature with a tick gauge, load), the memory (the Apps, System and Cache split from the host's readings, swap, the app using most) and a graphics card (driver, slot, for an NVIDIA card the watts it draws now, its use, memory and temperature, device nodes, the apps that use it and, for an NVIDIA card, whether apps can use it and what to do about it). A part the readings do not give is left out rather than guessed.
 * Used by: HardwarePage.
 */
import type { App, GraphicsStatus, HostHardware, HostSample } from '@/api';
import { formatBytes } from '@/lib/format';
import { Activity, Database, Monitor } from '@/icons/chrome';
import { AppIcon } from '@/ui/controls';
import { Link } from '@tanstack/react-router';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { SegmentBar } from '@frameer/components/ui/SegmentBar';
import { TickGauge } from '@frameer/components/ui/TickGauge';
import type { ReactNode } from 'react';
import { formatWatts } from './compass/compassText';
import { cpuTemperature } from './cpuTemperature';
import { GraphicsFoot } from './graphics/GraphicsParts';
import type { CSSProperties } from 'react';

const CARD = 'flex min-w-0 flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4';

export function CardHead({ icon, title, sub, aside }: { icon: ReactNode; title: string; sub?: ReactNode; aside?: ReactNode }) {
  return (
    <div className="flex items-start gap-3">
      <GlyphTile size={40}>{icon}</GlyphTile>
      <div className="min-w-0 flex-1">
        <h2 className="truncate text-[15px] font-[650] tracking-[-0.01em] text-[var(--ink)]">{title}</h2>
        {sub ? <p className="text-[12.5px] text-[var(--ink-2)]">{sub}</p> : null}
      </div>
      {aside}
    </div>
  );
}

export function ProcessorCard({ hardware, sample }: { hardware: HostHardware; sample: HostSample | null }) {
  const temp = cpuTemperature(sample, hardware);
  const { cpu } = hardware;
  return (
    <section aria-label="Processor" className={CARD}>
      <CardHead
        icon={<Activity className="h-5 w-5" />}
        title={cpu.model || 'Unknown processor'}
        sub={`${cpu.cores} ${cpu.cores === 1 ? 'core' : 'cores'} · ${cpu.threads} ${cpu.threads === 1 ? 'thread' : 'threads'}`}
      />
      {sample ? (
        <>
          <p className="text-[22px] font-[650] tabular-nums tracking-[-0.02em] text-[var(--ink)]">
            {Math.round(sample.cpu)}
            <small className="ml-1 text-sm font-medium text-[var(--ink-2)]">% now</small>
          </p>
          <SegmentBar label="Processor in use" total={100} format={(v) => `${Math.round(v)}%`} segments={[{ id: 'cpu', label: 'In use', value: sample.cpu, color: 'var(--coral)' }]} />
        </>
      ) : null}
      {temp !== null || sample ? (
        <Facts>
          {temp !== null ? (
            <Fact label="Temperature">
              <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
                {Math.round(temp)} °C
                <TickGauge value={temp} />
              </span>
            </Fact>
          ) : null}
          {sample ? <Fact label="Load, 1 · 5 · 15 min">{`${sample.load.one.toFixed(2)} · ${sample.load.five.toFixed(2)} · ${sample.load.fifteen.toFixed(2)}`}</Fact> : null}
        </Facts>
      ) : null}
    </section>
  );
}

export function MemoryCard({ hardware, sample, apps }: { hardware: HostHardware; sample: HostSample | null; apps: readonly App[] }) {
  const { total, swapTotal } = hardware.memory;
  const mem = sample?.mem;
  const parts = mem
    ? [
        { label: 'Apps', bytes: mem.apps, color: 'var(--coral)' },
        { label: 'System', bytes: mem.system, color: 'var(--hue-gray-stroke)' },
        { label: 'Cache', bytes: mem.cache, color: 'var(--sp-other)' },
      ]
    : [];
  const top = apps.filter((a) => a.usage && a.usage.memBytes > 0).sort((a, b) => (b.usage?.memBytes ?? 0) - (a.usage?.memBytes ?? 0))[0];
  return (
    <section aria-label="Memory" className={CARD}>
      <CardHead
        icon={<Database className="h-5 w-5" />}
        title={`${formatBytes(total)} memory`}
        sub={swapTotal > 0 ? `and ${formatBytes(swapTotal)} swap` : 'no swap'}
        aside={
          mem ? (
            <span className="text-[13px] tabular-nums text-[var(--ink-2)]">
              <b className="font-[650] text-[var(--ink)]">{formatBytes(mem.used)}</b> used
            </span>
          ) : null
        }
      />
      {mem ? (
        <>
          <SegmentBar label="Memory use" total={mem.total} format={formatBytes} segments={parts.map((p) => ({ id: p.label, label: p.label, value: p.bytes, color: p.color }))} />
          <ul className="sp-legend">
            {parts.map((p) => (
              <li key={p.label} style={{ '--k': p.color } as CSSProperties}>
                <span className="sp-sq" aria-hidden="true" />
                {p.label} <b>{formatBytes(p.bytes)}</b>
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {mem || top ? (
        <Facts>
          {mem && swapTotal > 0 ? <Fact label="Swap in use">{formatBytes(mem.swapUsed)}</Fact> : null}
          {top?.usage ? <Fact label="Most memory">{`${top.name} · ${formatBytes(top.usage.memBytes)}`}</Fact> : null}
        </Facts>
      ) : null}
    </section>
  );
}

/** A card without /dev/dri nodes has nothing to list for `devices:`; for the NVIDIA card its own state says whether apps can use it. `nvidia` is the status of the NVIDIA card Yard looks after; only the card in its slot shows it. */
export function GraphicsCard({ gpu, apps, nvidia, sample }: { gpu: HostHardware['gpus'][number]; apps: readonly App[]; nvidia?: GraphicsStatus | null; sample?: HostSample | null }) {
  // The apps' compose files carry no list of devices; `gpu` says the app asks for one.
  const users = apps.filter((a) => a.gpu);
  const own = nvidia?.card?.slot === gpu.slot ? nvidia : null;
  const now = own ? sample?.graphics : null;
  const driver = own?.driver.running ? `NVIDIA driver ${own.driver.running}` : gpu.driver ? `Driver ${gpu.driver}` : 'No driver';
  return (
    <section aria-label="Graphics" className={CARD}>
      <CardHead icon={<Monitor className="h-5 w-5" />} title={own?.card?.name ?? `${gpu.vendor || gpu.vendorId} graphics`} sub={`${driver} · ${gpu.slot}`} />
      {now ? (
        <>
          {now.power !== null ? (
            <p className="text-[22px] font-[650] tabular-nums tracking-[-0.02em] text-[var(--ink)]">
              {formatWatts(now.power)}
              <small className="ml-1 text-sm font-medium text-[var(--ink-2)]">now</small>
            </p>
          ) : null}
          {now.power !== null && now.powerLimit !== null ? (
            <SegmentBar label="Power drawn" total={now.powerLimit} format={formatWatts} segments={[{ id: 'power', label: 'Drawn', value: now.power, color: 'var(--coral)' }]} />
          ) : null}
          <Facts>
            {now.use !== null ? <Fact label="In use">{`${Math.round(now.use)}%`}</Fact> : null}
            {now.memUsed !== null && now.memTotal !== null ? <Fact label="Memory">{`${formatBytes(now.memUsed)} of ${formatBytes(now.memTotal)}`}</Fact> : null}
            {now.temp !== null ? (
              <Fact label="Temperature">
                <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
                  {Math.round(now.temp)} °C
                  <TickGauge value={now.temp} />
                </span>
              </Fact>
            ) : null}
            <Fact label="Over time">
              <Link to="/resources">Resources</Link>
            </Fact>
          </Facts>
        </>
      ) : null}
      {own && gpu.nodes.length === 0 ? null : (
        <Facts>
          <Fact label="For apps">{gpu.nodes.length > 0 ? <span className="font-mono text-[12.5px]">{gpu.nodes.join(', ')}</span> : 'None, no driver is bound'}</Fact>
          {users.length > 0 ? (
            <Fact label="Used by">
              <span className="inline-flex flex-wrap items-center justify-end gap-x-3 gap-y-1">
                {users.map((a) => (
                  <span key={a.slug} className="inline-flex items-center gap-1.5">
                    {a.icon ? <AppIcon initials={a.icon.initials} hue={a.icon.hue} size="sm" app={a} /> : null}
                    {a.name}
                  </span>
                ))}
              </span>
            </Fact>
          ) : null}
        </Facts>
      )}
      {own ? <GraphicsFoot status={own} /> : null}
    </section>
  );
}
