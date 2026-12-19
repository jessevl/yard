/**
 * @file index.tsx
 * @description The backup pictures features use: the three places with their words, the trip while a run goes or after a failure, and the layers of a backup's restore points. Each picture sits in a sized box that is there before its canvas chunk arrives; the words under the places are in the page, so no picture is the only place a state appears.
 * Used by: features/backups (BackupsPage, JobPanel), features/overview/BackupsCard.
 */
import { useEffect, useState } from 'react';
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { BackupJob, BackupsOverview } from '@/api';
import type { TripModel } from './drawTrip';
import { layersModel, placesModel, tripState, type LayersModel, type Place } from './model';

const PlacesCanvas = lazyPicture<{ places: readonly Place[] }>(() => import('./PlacesCanvas').then((m) => ({ default: m.PlacesCanvas })));
const TripCanvas = lazyPicture<{ model: TripModel }>(() => import('./TripCanvas').then((m) => ({ default: m.TripCanvas })));
const LayersCanvas = lazyPicture<{ model: LayersModel }>(() => import('./LayersCanvas').then((m) => ({ default: m.LayersCanvas })));

/** The three places with their words under them; `height` is the picture's height (170 desktop, 140 phone, 64 on Overview). */
export function PlacesStrip({ overview, appsRunning = true, heightClass, compact = false }: { overview: BackupsOverview; appsRunning?: boolean; heightClass: string; compact?: boolean }) {
  // The clock moves the freshness bands slowly: look again every five minutes.
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 300_000);
    return () => window.clearInterval(id);
  }, []);
  const places = placesModel(overview, now, appsRunning);
  return (
    <div data-testid="backup-places" className="flex flex-col gap-1">
      <PictureBox className={`w-full ${heightClass}`}>
        <PlacesCanvas places={places} />
      </PictureBox>
      <div className="grid grid-cols-3 gap-2 text-center">
        {places.map((p) => (
          <div key={p.key} className="min-w-0">
            <b className={`block truncate font-semibold text-[var(--ink)] ${compact ? 'text-xs' : 'text-[13px]'}`}>{p.title}</b>
            <span className={`block text-[var(--ink-2)] ${compact ? 'text-[11px] leading-snug' : 'text-xs'}`}>
              {p.words}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

/** The van's trip, only while a run is going: a failure is already told by the places strip, the card's Retry and Alerts, and the picture must not push the first action down. */
export function TripStrip({ overview, className }: { overview: BackupsOverview; className: string }) {
  const state = tripState(overview);
  if (state !== 'running') return null;
  const disk = overview.destinations.some((d) => (d.kind === 'usb' || d.kind === 'local') && d.available);
  return (
    <PictureBox className={className}>
      <TripCanvas model={{ failed: false, disk }} />
    </PictureBox>
  );
}

/** A backup's restore points as layers. */
export function LayersPicture({ job, running = false, className }: { job: BackupJob; running?: boolean; className?: string }) {
  const model = layersModel(job, running);
  // Nothing kept yet: no empty box in the panel.
  if (model.points === 0 && !model.failedLast) return null;
  return (
    <PictureBox className={className}>
      <LayersCanvas model={model} />
    </PictureBox>
  );
}
