/**
 * @file logText.ts
 * @description What the Logs view does with the lines it holds: the level of a line read from its text (apps write plain text, so this is a guess from words like ERROR and WARN), the search and level filter, and the text of a downloaded file. Pure, so the filters are tested.
 * Used by: LogsView.
 */
import type { LogLine } from '@/api';

export type LogLevel = 'error' | 'warn' | 'info';
export type LevelFilter = 'all' | 'warn' | 'error';

/** error for ERROR, ERR, FATAL, PANIC and CRITICAL; warn for WARN and WARNING; everything else is info. */
export function levelOf(text: string): LogLevel {
  if (/\b(ERROR|ERR|FATAL|PANIC|CRITICAL)\b/i.test(text)) return 'error';
  if (/\b(WARN|WARNING)\b/i.test(text)) return 'warn';
  return 'info';
}

/** Lines at or above the level that contain every word typed (any case). `warn` includes errors. */
export function filterLines(lines: readonly LogLine[], query: string, level: LevelFilter): LogLine[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0 && level === 'all') return lines as LogLine[];
  return lines.filter((line) => {
    if (level !== 'all') {
      const found = levelOf(line.text);
      if (found === 'info' || (level === 'error' && found !== 'error')) return false;
    }
    const hay = `${line.text} ${line.service} ${line.container}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

/** One line per log line: time, the service when several are mixed, the text. */
export function logFileText(lines: readonly LogLine[], withService: boolean): string {
  return `${lines.map((line) => `${line.time} ${withService ? `${line.service || line.container} ` : ''}${line.text}`).join('\n')}\n`;
}
