/**
 * @file useAnalysis.ts
 * @description Runs the draft's analysis once the person pauses typing: every change to the file or the form marks the draft dirty, and 450 ms later the store asks the server what it found. The wait keeps the server from parsing on every keystroke; a newer text always wins over an older answer (the store drops stale ones).
 * Used by: the New app page and the Compose tab.
 */
import { useEffect } from 'react';
import { useComposeStore } from '@/stores/composeStore';

export const ANALYZE_DELAY_MS = 450;

export function useAnalysis(): void {
  const dirty = useComposeStore((s) => s.dirty);
  const compose = useComposeStore((s) => s.compose);
  const form = useComposeStore((s) => s.form);
  const mode = useComposeStore((s) => s.mode);
  useEffect(() => {
    if (!dirty) return;
    const timer = setTimeout(() => void useComposeStore.getState().analyze(), ANALYZE_DELAY_MS);
    return () => clearTimeout(timer);
  }, [dirty, compose, form, mode]);
}
