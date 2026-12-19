/**
 * @file diskName.ts
 * @description The one friendly name of a disk that has no name of its own: its size and the maker from its model ("8 TB Toshiba", "5 TB Elements"). Every screen that has to call an unnamed disk something (first run, Storage, Backups, Overview) uses it, so a disk never goes by two names.
 * Used by: the first-run disks and apps steps, the Storage disk title, the placement lines and the backup destination step.
 */
import { formatBytes } from './format';

const MAKERS: Record<string, string> = { WDC: 'WD', ST: 'Seagate', TOSHIBA: 'Toshiba', HGST: 'HGST', SAMSUNG: 'Samsung' };

function maker(model: string): string {
  const first = model.trim().split(/\s+/)[0] ?? '';
  const seagate = /^ST\d/.test(first) ? 'ST' : first.toUpperCase();
  return MAKERS[seagate] ?? first;
}

/** "8 TB Toshiba" from the model and size; the name or serial when Yard knows neither. */
export function friendlyDiskName(d: { name?: string; model?: string; serial?: string; size?: number }): string {
  if (d.name) return d.name;
  if (!d.model) return d.serial ?? '';
  return d.size ? `${formatBytes(d.size)} ${maker(d.model)}` : d.model;
}
