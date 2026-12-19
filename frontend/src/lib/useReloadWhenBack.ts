/**
 * @file useReloadWhenBack.ts
 * @description While `active`, asks /api/health every three seconds and reloads the page once Yard has gone away and answers again: used after Yard was asked to restart, so the sign-in shows what the restart changed (restored settings). If Yard is never seen away (the restart was quicker than a poll), it reloads after 30 seconds of answers.
 * Used by: the restore panel (RestoreSettings, RestoreEverything).
 */
import { useEffect } from 'react';
import { getHealth } from '@/api';

const EVERY_MS = 3000;
const FALLBACK_MS = 30000;

export function useReloadWhenBack(active: boolean): void {
  useEffect(() => {
    if (!active) return;
    // An answer before Yard went away comes from the old process, which is still stopping: it does not count.
    let away = false;
    const started = Date.now();
    const timer = window.setInterval(() => {
      getHealth()
        .then(() => {
          if (away || Date.now() - started > FALLBACK_MS) window.location.reload();
        })
        .catch(() => {
          away = true;
        });
    }, EVERY_MS);
    return () => window.clearInterval(timer);
  }, [active]);
}
