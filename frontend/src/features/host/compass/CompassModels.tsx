/**
 * @file CompassModels.tsx
 * @description Compass's models and the disk they are on: each model with what it is for, its state in words, a meter with bytes, speed and time left while it downloads or is checked, the last failure and when, its size on disk, the memory it takes once loaded and where its files are; the first start's download explained; then the disk Compass's data is on, split into models, caches, counts and tokens, the rest of the disk and what is free.
 * Used by: CompassPage.
 */
import type { CSSProperties } from 'react';
import type { CompassInsight, CompassModelInfo } from '@/api';
import { LineIcon } from '@/icons/LineIcon';
import { formatBytes, formatWhen } from '@/lib/format';
import { Card, CardHeader } from '@/ui/Card';
import { Meter } from '@/ui/Meter';
import { SegmentBar } from '@frameer/components/ui/SegmentBar';
import { StatusWord, type StatusTone } from '@frameer/components/ui/StatusWord';
import { FEATURE, MODEL_ICON, componentInfo, formatEta } from './compassText';

const STATE: Record<string, { tone: StatusTone; word: string }> = {
  ready: { tone: 'ok', word: 'Ready' },
  download: { tone: 'quiet', word: 'Downloading' },
  verify: { tone: 'quiet', word: 'Checking' },
  load: { tone: 'quiet', word: 'Loading' },
  waiting: { tone: 'quiet', word: 'Waiting its turn' },
  failed: { tone: 'warn', word: 'Failed, trying again' },
  off: { tone: 'quiet', word: 'Not used' },
};

const LOCATION: Record<string, string> = { data: 'Downloaded', shared: 'From a shared model folder' };

function ModelRow({ model }: { model: CompassModelInfo }) {
  const state = STATE[model.state] ?? { tone: 'quiet' as StatusTone, word: model.state };
  const feature = FEATURE[model.id] ?? model.id;
  const t = model.transfer;
  const pct = t && t.total > 0 ? (t.bytes / t.total) * 100 : 0;
  return (
    <li className="flex flex-col gap-2 border-t border-[var(--line)] py-3 first:border-t-0 first:pt-0" data-testid={`compass-model-${model.id}`}>
      <div className="flex min-w-0 items-center gap-3">
        <span className="grid h-9 w-9 flex-shrink-0 place-items-center rounded-[var(--radius-tab)] bg-[var(--paper-2)] text-[var(--ink-2)]">
          <LineIcon name={MODEL_ICON[model.id] ?? 'box'} size={18} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13.5px] font-[550] text-[var(--ink)]">{feature}</span>
          <span className="block truncate text-[12.5px] text-[var(--ink-2)]">
            {model.title} · {componentInfo(model.component).label}
            {model.location ? ` · ${LOCATION[model.location] ?? model.location}` : ''}
          </span>
        </span>
        <span className="hidden flex-col items-end text-right text-[12.5px] tabular-nums text-[var(--ink-2)] sm:flex">
          <span>
            <span className="text-[var(--ink)]">{formatBytes(model.size)}</span> {model.on_disk >= model.size ? 'on disk' : 'in all'}
          </span>
          <span>{model.memory > 0 ? `${formatBytes(model.memory)} in memory` : 'not in memory'}</span>
        </span>
        <span className="w-[9.5rem] flex-shrink-0 text-right max-sm:w-auto">
          <StatusWord tone={state.tone}>{state.word}</StatusWord>
        </span>
      </div>
      {t ? (
        <div className="ml-12 flex flex-col gap-1.5">
          <Meter progress percent={pct} label={`${feature}: ${state.word}, ${Math.round(pct)} percent`} />
          <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">
            {formatBytes(t.bytes)} of {formatBytes(t.total)}
            {t.speed > 0 ? ` · ${formatBytes(t.speed)}/s` : ''}
            {t.eta_s > 0 ? ` · about ${formatEta(t.eta_s)} left` : ''}
          </span>
        </div>
      ) : null}
      {model.error ? (
        <p className="ml-12 text-[12.5px] text-[var(--ink-2)]" role="status">
          {model.failed_attempts && model.failed_attempts > 1 ? `Failed ${model.failed_attempts} times` : 'Failed'}
          {model.error_at ? ` ${formatWhen(model.error_at)}` : ''}: {model.error}. Compass tries again on its own, waiting longer each time.
        </p>
      ) : null}
    </li>
  );
}

export function CompassModels({ insight }: { insight: CompassInsight }) {
  const used = insight.models.filter((m) => m.state !== 'off');
  const ready = used.filter((m) => m.state === 'ready').length;
  const onDisk = used.reduce((n, m) => n + m.on_disk, 0);
  const total = used.reduce((n, m) => n + m.size, 0);
  const downloading = used.some((m) => m.state !== 'ready');
  return (
    <Card label="Models">
      <CardHeader title="Models" meta={`${ready} of ${used.length} ready · ${formatBytes(onDisk)} of ${formatBytes(total)} on disk`} />
      <ul className="flex flex-col" data-testid="compass-models">
        {insight.models.map((m) => (
          <ModelRow key={m.id} model={m} />
        ))}
      </ul>
      <p className="text-[12.5px] text-[var(--ink-2)]">
        {downloading
          ? `The first start downloads about ${formatBytes(total)} from Hugging Face and GitHub, each file checked against its pinned fingerprint. A download that stops is resumed. Each feature appears in the apps as soon as its own model is ready; writing comes last.`
          : 'Downloaded once and kept across updates. Backups leave the models out: they can be downloaded again.'}
      </p>
    </Card>
  );
}

const STORAGE_PARTS = [
  { id: 'models', label: 'Models', color: 'var(--chart-1)' },
  { id: 'cache', label: 'Caches', color: 'var(--chart-2)' },
  { id: 'counts', label: 'Counts and tokens', color: 'var(--chart-3)' },
  { id: 'other', label: 'Everything else', color: 'var(--hue-gray-stroke)' },
] as const;

/** The legend in the space legend's style: a square, the part and its size. */
function Legend({ parts }: { parts: readonly { id: string; label: string; value: number; color: string }[] }) {
  return (
    <ul className="sp-legend">
      {parts.map((p) => (
        <li key={p.id} style={{ '--k': p.color } as CSSProperties}>
          <span className="sp-sq" aria-hidden="true" />
          {p.label} <b>{formatBytes(p.value)}</b>
        </li>
      ))}
    </ul>
  );
}

export function CompassStorage({ insight }: { insight: CompassInsight }) {
  const d = insight.disk;
  if (!d.size) return null;
  const cache = d.cache + d.audio;
  const counts = d.usage + d.tokens;
  const other = Math.max(0, d.size - d.free - d.models - cache - counts);
  const values: Record<string, number> = { models: d.models, cache, counts, other };
  const parts = STORAGE_PARTS.map((p) => ({ ...p, value: values[p.id] ?? 0 }));
  return (
    <Card label="Storage">
      <CardHeader title="Storage" meta={`${formatBytes(d.free)} free of ${formatBytes(d.size)} on Compass's disk`} />
      <SegmentBar label={parts.map((p) => `${p.label} ${formatBytes(p.value)}`).join(', ') + `, ${formatBytes(d.free)} free`} total={d.size} height={10} format={formatBytes} segments={parts} />
      <Legend parts={[...parts, { id: 'free', label: 'Free', value: d.free, color: 'var(--paper-3)' }]} />
      <dl className="grid gap-x-6 gap-y-1.5 text-[12.5px] [grid-template-columns:repeat(auto-fill,minmax(190px,1fr))]">
        {[
          ['Result cache', d.cache, 'Answers kept so a repeat is instant'],
          ['Speech cache', d.audio, 'Spoken articles, kept for a while'],
          ['Usage counts', d.usage, 'Ten-minute counts per app, 8 days'],
          ['Token store', d.tokens, "Each app's key, hashed"],
        ].map(([label, value, note]) => (
          <div key={label as string} className="flex min-w-0 flex-col">
            <dt className="text-[var(--ink-2)]">{label}</dt>
            <dd className="tabular-nums text-[var(--ink)]">
              {formatBytes(value as number)} <span className="text-[var(--ink-2)]">· {note}</span>
            </dd>
          </div>
        ))}
      </dl>
      {d.models_shared > 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">{formatBytes(d.models_shared)} of models are read from a shared model folder and take no room here.</p> : null}
    </Card>
  );
}
