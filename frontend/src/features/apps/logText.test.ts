/**
 * @file logText.test.ts
 * @description The log filters: level from the words of a line, search over words, and the downloaded file's lines.
 */
import { describe, expect, it } from 'vitest';
import type { LogLine } from '@/api';
import { filterLines, levelOf, logFileText } from './logText';

const line = (text: string, service = 'web'): LogLine => ({ time: '2026-10-30T10:00:00Z', stream: 'stdout', text, container: `app-${service}-1`, service });

const lines = [line('LOG started'), line('WARN disk is slow'), line('ERROR could not connect to database', 'db'), line('Fatal: out of memory', 'db')];

describe('log filters', () => {
  it('reads the level from the line', () => {
    expect(levelOf('GET /ping 200')).toBe('info');
    expect(levelOf('[warning] cache is cold')).toBe('warn');
    expect(levelOf('err: broke')).toBe('error');
    expect(levelOf('terror of the deep')).toBe('info');
  });

  it('keeps warnings and errors for the warn level and errors only for the error level', () => {
    expect(filterLines(lines, '', 'warn').map((l) => l.text)).toEqual(['WARN disk is slow', 'ERROR could not connect to database', 'Fatal: out of memory']);
    expect(filterLines(lines, '', 'error').map((l) => l.text)).toEqual(['ERROR could not connect to database', 'Fatal: out of memory']);
    expect(filterLines(lines, '', 'all')).toHaveLength(4);
  });

  it('searches every word in any case, including the service', () => {
    expect(filterLines(lines, 'CONNECT database', 'all')).toHaveLength(1);
    expect(filterLines(lines, 'db', 'all')).toHaveLength(2);
    expect(filterLines(lines, 'nothing', 'all')).toEqual([]);
  });

  it('writes one line per entry for a download', () => {
    expect(logFileText([line('hello')], false)).toBe('2026-10-30T10:00:00Z hello\n');
    expect(logFileText([line('hello', 'db')], true)).toBe('2026-10-30T10:00:00Z db hello\n');
  });
});
