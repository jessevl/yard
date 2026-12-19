/**
 * @file usePrebuilt.ts
 * @description Loads the catalogue and the suite on mount and keeps asking every few seconds while an app is installing or being claimed, so "Installing" turns into Running and the setup link without a reload.
 * Used by: the Pre-built apps page.
 */
import { useEffect } from 'react';
import { suiteBusy, useSuiteStore } from '@/stores/suiteStore';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { useSuite } from '@/ui/useSuite';

const POLL_MS = 2500;

export function usePrebuilt() {
  useSuite();
  const installing = useCatalogueStore((s) => s.entries.some((e) => e.state === 'installing'));
  const busy = useSuiteStore((s) => suiteBusy(s.apps)) || installing;
  useEffect(() => {
    void useCatalogueStore.getState().load();
  }, []);
  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => void useCatalogueStore.getState().load(), POLL_MS);
    return () => clearInterval(timer);
  }, [busy]);
}
