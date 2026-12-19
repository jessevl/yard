/**
 * @file format.ts
 * @description Formatting for the numbers Yard shows everywhere: sizes, percentages, network rates, link speeds, uptime and the time of an event, as on the Overview, Apps and Disks screens.
 * Used by: stat tiles, tables, the activity feed, disk rows and the charts.
 */

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'] as const;

/** One decimal below 10, none above; never "10.0". */
function trim(value: number): string {
  const text = value.toFixed(value >= 10 ? 0 : 1);
  return text.endsWith('.0') ? text.slice(0, -2) : text;
}

/** A size split into its number and unit, for the big numbers of the stat tiles ("9.8" "GB"). */
export function bytesParts(bytes: number): { value: string; unit: string } {
  if (!Number.isFinite(bytes) || bytes < 0) return { value: '—', unit: '' };
  let value = bytes;
  let unit = 0;
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000;
    unit++;
  }
  return { value: unit === 0 ? String(Math.round(value)) : trim(value), unit: UNITS[unit] ?? 'B' };
}

/**
 * formatBytes uses decimal units, as disk makers and file managers do (an 8 TB disk shows as 8 TB, not 7.3 TiB).
 * One decimal below 10, none above: 4.9 TB, 640 GB.
 */
export function formatBytes(bytes: number): string {
  const { value, unit } = bytesParts(bytes);
  return unit ? `${value} ${unit}` : value;
}

/** A share in percent with one decimal ("11.4%", "0.8%"); "—" when unknown. */
export function formatPercent(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—';
  return `${value.toFixed(digits)}%`;
}

/** A network rate from bytes per second, in bits as routers show it: "42" "Mb/s". */
export function rateParts(bytesPerSecond: number): { value: string; unit: string } {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond < 0) return { value: '—', unit: '' };
  const bits = bytesPerSecond * 8;
  if (bits >= 1e9) return { value: trim(bits / 1e9), unit: 'Gb/s' };
  if (bits >= 1e6) return { value: trim(bits / 1e6), unit: 'Mb/s' };
  return { value: trim(bits / 1e3), unit: 'kb/s' };
}

export function formatRate(bytesPerSecond: number): string {
  const { value, unit } = rateParts(bytesPerSecond);
  return unit ? `${value} ${unit}` : value;
}

/** Bytes per second as a disk shows it: "3.1 MB/s". */
export function formatThroughput(bytesPerSecond: number): string {
  return `${formatBytes(bytesPerSecond)}/s`;
}

/** A link speed in Mb/s: "1 Gb/s", "2.5 Gb/s", "100 Mb/s"; empty when unknown. */
export function formatLinkSpeed(mbps: number): string {
  if (!mbps || mbps <= 0) return '';
  return mbps >= 1000 ? `${trim(mbps / 1000)} Gb/s` : `${mbps} Mb/s`;
}

/** "up 23 days", "up 5 hours", "up 12 minutes". */
export function formatUptime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '';
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return `up ${days} ${days === 1 ? 'day' : 'days'}`;
  const hours = Math.floor(seconds / 3600);
  if (hours >= 1) return `up ${hours} ${hours === 1 ? 'hour' : 'hours'}`;
  const minutes = Math.max(1, Math.floor(seconds / 60));
  return `up ${minutes} ${minutes === 1 ? 'minute' : 'minutes'}`;
}

/** PocketBase writes "2026-10-22 11:05:12.034Z"; Date wants a T. */
export function parseTime(value: string): Date {
  return new Date(value.includes('T') ? value : value.replace(' ', 'T'));
}

/** When something happened, as the activity card shows it: "13:42" today, "Tue" this week, "12 Oct" before. */
export function formatWhen(value: string, now: Date = new Date()): string {
  const date = parseTime(value);
  if (Number.isNaN(date.getTime())) return '';
  const sameDay = date.toDateString() === now.toDateString();
  if (sameDay) return date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
  if (now.getTime() - date.getTime() < 6 * 86400 * 1000) return date.toLocaleDateString('en-GB', { weekday: 'short' });
  return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
}

/** A clock time as the whole app writes it: 24 hour, "16:58". */
export function formatClock(date: Date): string {
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
}

/** A full date and time for titles and the alerts list: "22 Oct, 14:02". */
export function formatDateTime(value: string): string {
  const date = parseTime(value);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
}
