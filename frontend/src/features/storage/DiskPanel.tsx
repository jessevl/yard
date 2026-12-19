/**
 * @file DiskPanel.tsx
 * @description A disk's side panel: the jar with the model, the serial in mono, a status word and the space pill; Facts for its health (temperature with a gauge, hours powered on, the SMART counts with the rising ones marked, wear, the last self-test and when they run) with "Run a long test"; Facts for the disk itself (type, size, filesystem, path on the server, what it is for); "If this disk failed" as a row per thing on it with what its backup state means, then the map's sentence; and the actions (eject, mount, forget, set up). What the findings advise comes first.
 * Used by: the Disks screen, through the shell's side panel slot.
 */
import { useEffect, useState, type ReactNode } from 'react';
import { getDisk, requestErrorMessage, type BackupState, type Disk, type DiskDetail, type MapDisk, type MapPart } from '@/api';
import { AlertTriangle, Loader2 } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { DiskJar } from '@/pictures/jars';
import { useDisksStore } from '@/stores/disksStore';
import { Banner, OUTLINE_BUTTON } from '@/ui/controls';
import { Kicker } from '@/ui/Card';
import { ErrorLine } from '@/ui/Page';
import { PanelNote } from '@/ui/Property';
import { KindTag } from '@/ui/space/KindTag';
import { SpacePill } from '@/ui/space/SpacePill';
import type { SpaceKind } from '@/ui/space/kinds';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { StatusWord, type StatusTone } from '@frameer/components/ui/StatusWord';
import { TickGauge } from '@frameer/components/ui/TickGauge';
import { layersOf, segmentsFor } from './diskGroups';
import { diskStatus, longScheduleText, poweredOn, shortScheduleText } from './diskText';
import { ScheduleDialog } from './ScheduleDialog';
import { StatusDotWord } from '@/ui/StatusDotWord';

/** A rising SMART count says so in a word; a steady one is just the number. */
function Count({ label, value, rose }: { label: string; value: number; rose: boolean }) {
  return <Fact label={label}>{rose ? <StatusWord tone="warn">{`${value}, rising`}</StatusWord> : <span className="tabular-nums">{value}</span>}</Fact>;
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2" aria-label={title}>
      <Kicker as="h3">{title}</Kicker>
      {children}
    </section>
  );
}

/** What a failure of the disk means for one thing on it, from its backup state. */
const IF_LOST: Partial<Record<BackupState, { tone: StatusTone; word: string }>> = {
  covered: { tone: 'ok', word: 'In a backup' },
  stale: { tone: 'warn', word: 'Backup out of date' },
  failing: { tone: 'bad', word: 'Backup failing' },
  uncovered: { tone: 'warn', word: 'Lost: no backup' },
  skipped: { tone: 'quiet', word: 'Skipped, by choice' },
};

function kindsOf(disk: Disk): SpaceKind[] {
  if (disk.role === 'backup') return ['backups'];
  return [...(disk.use.includes('apps') ? (['appData'] as const) : []), ...(disk.use.includes('files') ? (['files'] as const) : [])];
}
const KIND_WORD: Record<SpaceKind, string> = { appData: 'App data', files: 'Files', backups: 'Backups', other: 'Other' };

export function DiskPanel({ disk, onSetup, mapDisk }: { disk: Disk; onSetup: () => void; /** This disk in the storage map: its parts and the sentence on what comes back and what is lost. */ mapDisk?: MapDisk }) {
  const [detail, setDetail] = useState<DiskDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const { test, eject, mount, forget, actionError } = useDisksStore();
  const watch = `${disk.serial}|${disk.health}|${disk.testRunning}|${disk.mounted}|${disk.role}`;

  useEffect(() => {
    let live = true;
    getDisk(disk.serial)
      .then((d) => live && (setDetail(d), setError(null)))
      .catch((e) => live && setError(requestErrorMessage(e, 'Yard could not read this disk.')));
    return () => {
      live = false;
    };
    // The list changes whenever any disk does; reading again only when this disk's watched facts changed keeps the panel calm.
  }, [watch, disk.serial]);

  const smart = detail?.smart ?? null;
  const base = detail?.baseline?.base;
  const rose = (now: number, was: number | undefined) => was !== undefined && now > was;
  const segments = segmentsFor(disk, mapDisk);
  const total = mapDisk?.bytes && mapDisk.bytes > 0 ? mapDisk.bytes : (disk.usage?.size ?? disk.size);
  const kinds = kindsOf(disk);
  const canEject = disk.mounted && disk.role !== 'system' && (disk.kind === 'USB' || disk.role === 'backup');
  const lost: MapPart[] = (mapDisk?.parts ?? []).filter((p) => !p.inFolder && IF_LOST[p.backup.state]);
  const lastTest = smart?.tests?.[0];
  const reading = disk.attached && !disk.ejected && !disk.new;

  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="disk-panel">
      <div className="flex items-center gap-3.5">
        <DiskJar disk={disk} size={58} layers={layersOf(mapDisk)} />
        <div className="flex min-w-0 flex-col gap-1.5">
          <b className="truncate text-[15px] font-[650] text-[var(--ink)]">{disk.model || disk.name || disk.serial}</b>
          <span className="truncate font-mono text-[11.5px] text-[var(--ink-2)]">{[disk.path, disk.serial].filter(Boolean).join(' · ')}</span>
          <StatusDotWord status={diskStatus(disk)} />
        </div>
      </div>
      {total > 0 && disk.attached && !disk.ejected ? <SpacePill segments={segments} total={total} className="self-start" /> : null}
      <ErrorLine message={error ?? actionError} />
      {(disk.findings ?? []).map((f) => (
        <Banner key={f.kind} tone={f.level === 'failed' ? 'bad' : 'warn'} icon={<AlertTriangle className="h-4 w-4" aria-hidden="true" />} title={f.title}>
          {f.advice}
        </Banner>
      ))}
      {disk.ejected ? <PanelNote>Ejected: it is safe to unplug. Plug it in again, or press Connect, to use it.</PanelNote> : null}

      {reading && disk.smartSupported && smart ? (
        <Group title="Health">
          {smart.asleep ? <PanelNote>Asleep: showing the last reading. Yard leaves a sleeping disk alone.</PanelNote> : null}
          <Facts>
            {disk.temperature !== null ? (
              <Fact label="Temperature">
                <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
                  <span className="tabular-nums">{disk.temperature} °C</span>
                  <TickGauge value={disk.temperature} />
                </span>
              </Fact>
            ) : null}
            <Fact label="Powered on">
              <span className="tabular-nums">{disk.powerOnHours.toLocaleString('en-GB')} hours</span>
              <span className="text-[var(--ink-2)]"> · {poweredOn(disk.powerOnHours).replace(' on', '')}</span>
            </Fact>
            <Count label="Reallocated sectors" value={smart.reallocated} rose={rose(smart.reallocated, base?.reallocated)} />
            <Count label="Pending sectors" value={smart.pending} rose={smart.pending > 0} />
            <Count label="Uncorrectable" value={smart.uncorrectable} rose={rose(smart.uncorrectable, base?.uncorrectable) || smart.uncorrectable > 0} />
            <Count label="Interface errors" value={smart.crc} rose={rose(smart.crc, base?.crc)} />
            {smart.wearUsed >= 0 ? <Fact label="Wear">{smart.wearUsed}% of rated writes used</Fact> : null}
            {lastTest ? (
              <Fact label="Last self-test">
                {lastTest.type.replace(' offline', '')} · {lastTest.passed ? 'passed' : lastTest.result}
              </Fact>
            ) : null}
            {detail?.schedule ? (
              <>
                <Fact label="Short test">{shortScheduleText(detail.schedule.short)}</Fact>
                <Fact label="Long test">{longScheduleText(detail.schedule.long)}</Fact>
              </>
            ) : null}
          </Facts>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={OUTLINE_BUTTON} disabled={disk.testRunning} onClick={() => void test(disk.serial, 'long')}>
              {disk.testRunning ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
              {disk.testRunning ? 'Test running…' : 'Run a long test'}
            </button>
            <button type="button" className={OUTLINE_BUTTON} disabled={disk.testRunning} onClick={() => void test(disk.serial, 'short')}>
              Run a short test
            </button>
            {detail?.schedule ? (
              <button type="button" className={OUTLINE_BUTTON} onClick={() => setEditing(true)}>
                Change times
              </button>
            ) : null}
          </div>
        </Group>
      ) : reading ? (
        <PanelNote>{smart?.asleep ? 'Asleep: Yard has not read this disk yet and leaves a sleeping disk alone.' : disk.smartSupported ? 'Reading SMART…' : 'This disk gives no SMART data (some USB bridges hide it), so Yard cannot watch its health.'}</PanelNote>
      ) : null}

      {!disk.new ? (
        <Group title="The disk">
          <Facts>
            <Fact label="Type">{disk.attached ? disk.kind : 'Not attached'}</Fact>
            {disk.size > 0 ? <Fact label="Size">{formatBytes(disk.size)}</Fact> : null}
            {disk.fs ? <Fact label="Filesystem">{disk.fs}</Fact> : null}
            {disk.mount || disk.path ? (
              <Fact label="Details">
                <details className="text-right">
                  <summary className="cursor-pointer rounded-sm text-xs text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Show path</summary>
                  <span className="font-mono text-xs">{disk.mount || disk.path}</span>
                </details>
              </Fact>
            ) : null}
            {kinds.length > 0 ? (
              <Fact label="For">
                <span className="inline-flex flex-wrap justify-end gap-1.5">
                  {kinds.map((k) => (
                    <KindTag key={k} kind={k}>
                      {KIND_WORD[k]}
                    </KindTag>
                  ))}
                </span>
              </Fact>
            ) : null}
          </Facts>
        </Group>
      ) : null}

      {mapDisk && !disk.new && (lost.length > 0 || mapDisk.ifLost) ? (
        <Group title="If this disk failed">
          {lost.length > 0 ? (
            <Facts>
              {lost.map((p) => {
                const state = IF_LOST[p.backup.state];
                return (
                  <Fact key={`${p.kind}:${p.ref}:${p.label}`} label={<span className="text-[var(--ink)]">{p.label}</span>}>
                    {state ? <StatusWord tone={state.tone}>{state.word}</StatusWord> : null}
                  </Fact>
                );
              })}
            </Facts>
          ) : null}
          {mapDisk.ifLost ? <PanelNote>{mapDisk.ifLost}</PanelNote> : null}
        </Group>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {disk.new ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={onSetup}>
            Set up this disk
          </button>
        ) : null}
        {canEject ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void eject(disk.serial)}>
            Eject safely
          </button>
        ) : null}
        {disk.attached && !disk.mounted && disk.managed && !disk.new ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void mount(disk.serial)}>
            Connect
          </button>
        ) : null}
        {!disk.attached ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void forget(disk.serial)}>
            Forget this disk
          </button>
        ) : null}
      </div>
      {editing && detail?.schedule ? <ScheduleDialog serial={disk.serial} schedule={detail.schedule} onSaved={(s) => setDetail({ ...detail, schedule: s })} onClose={() => setEditing(false)} /> : null}
    </div>
  );
}
