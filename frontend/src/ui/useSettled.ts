/**
 * @file useSettled.ts
 * @description Whether a page has what decides its layout (or has waited long enough), so it draws once instead of shifting as each read arrives.
 * Used by: Overview and Apps, Disks, Alerts, Backups, People and Resources (with PageSkeleton).
 */
import { useEffect, useState } from 'react';

/** True once `ready` has been true, or after `fallbackMs` whatever happens, so a read that never answers cannot hold a page back for good. */
export function useSettled(ready: boolean, fallbackMs = 2500): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setLate(true), fallbackMs);
    return () => window.clearTimeout(timer);
  }, [fallbackMs]);
  const [seen, setSeen] = useState(ready);
  if (ready && !seen) setSeen(true);
  return seen || ready || late;
}
