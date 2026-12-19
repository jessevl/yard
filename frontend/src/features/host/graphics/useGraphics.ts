/**
 * @file useGraphics.ts
 * @description Reads the graphics card's status for as long as the page is open: every 2 s while a setup or a restart runs, every 30 s otherwise.
 * Used by: CompassPage, HardwarePage.
 */
import { useEffect } from 'react';
import type { GraphicsStatus } from '@/api';
import { isSettingUp, useGraphicsStore } from '@/stores/graphicsStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';

export function useGraphics(): GraphicsStatus | null {
  const { status, load } = useGraphicsStore();
  const restarting = useHostUpdatesStore((s) => s.run?.kind === 'restart' || s.offline);
  const often = isSettingUp(status) || restarting;
  useEffect(() => {
    void load();
    const timer = setInterval(() => void load(), often ? 2000 : 30_000);
    return () => clearInterval(timer);
  }, [load, often]);
  return status;
}
