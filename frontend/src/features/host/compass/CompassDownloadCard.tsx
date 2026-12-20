/**
 * @file CompassDownloadCard.tsx
 * @description How far Compass's own image is: a bar with the bytes, the speed and the time left, then the unpacking, and what happens meanwhile (a running Compass keeps answering; on a first start its models follow).
 * Used by: CompassPage.
 */
import type { CompassDownload } from '@/api';
import { formatBytes, formatThroughput } from '@/lib/format';
import { Card, CardHeader } from '@/ui/Card';
import { Meter } from '@/ui/Meter';
import { formatEta } from './compassText';

interface Props {
  download: CompassDownload;
  /** A Compass that runs already answers until the new one is here. */
  answers: boolean;
  /** The size of the models still to come, or null when they are on this server. */
  models: string | null;
}

export function CompassDownloadCard({ download: d, answers, models }: Props) {
  const unpacking = d.stage === 'unpack';
  const pct = d.total > 0 ? Math.round((d.done / d.total) * 100) : 0;
  const title = unpacking ? 'Unpacking Compass' : 'Downloading Compass';
  const line = unpacking
    ? `${formatBytes(d.total)} downloaded`
    : d.total > 0
      ? `${formatBytes(d.done)} of ${formatBytes(d.total)}${d.speed ? ` · ${formatThroughput(d.speed)}` : ''}${d.left ? ` · about ${formatEta(d.left)} left` : ''}`
      : 'Asking how large it is…';
  return (
    <Card label="Compass's download">
      <CardHeader title={title} meta={answers ? 'Compass keeps answering until this is done' : models ? `Its models follow, about ${models}` : undefined} />
      <div className="flex flex-col gap-1.5" data-testid="compass-download">
        <Meter progress size="lg" percent={pct} label={`${title}, ${pct} percent`} />
        <span className="flex gap-3 text-[12.5px] tabular-nums text-[var(--ink-2)]">
          <span className="min-w-0 flex-1">{line}</span>
          <span>{pct}%</span>
        </span>
      </div>
    </Card>
  );
}
