/**
 * @file endText.ts
 * @description What the person is told when a shell session ends: the exit code in words (126 and 127 mean the container has no shell), the idle timeout, or the connection error.
 * Used by: the terminal view.
 */
import type { ShellEnd } from '@/api';

export function endText(end: ShellEnd): string {
  if (end.kind === 'exit') return end.code === 0 ? 'The shell ended.' : end.code === 126 || end.code === 127 ? `This container has no shell (exit code ${end.code}).` : `The shell ended with exit code ${end.code}.`;
  if (end.kind === 'timeout') return end.message || 'The shell was closed after being idle for 30 minutes.';
  if (end.kind === 'error') return end.message;
  return 'The connection was closed.';
}
