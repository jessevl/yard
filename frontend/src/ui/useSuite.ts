/**
 * @file useSuite.ts
 * @description Loads the suite on mount and keeps asking every few seconds while an app is still deploying or being claimed, so "Installing…" turns into the setup link without a reload.
 * Used by: the first-run apps step and the suite section of New app.
 */
import { useEffect } from 'react';
import { suiteBusy, useSuiteStore } from '@/stores/suiteStore';

const POLL_MS = 2500;

export function useSuite() {
  const apps = useSuiteStore((s) => s.apps);
  const busy = suiteBusy(apps);
  useEffect(() => {
    void useSuiteStore.getState().load();
  }, []);
  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => void useSuiteStore.getState().load(), POLL_MS);
    return () => clearInterval(timer);
  }, [busy]);
}
