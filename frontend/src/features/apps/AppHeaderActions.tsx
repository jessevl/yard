/**
 * @file AppHeaderActions.tsx
 * @description The buttons in an app's header: Open when the app has an address (a route name or a published port), Start when it is stopped or Stop and Restart when it runs, and a "…" menu with the rest: Review update, Roll back (when History holds a version to go back to), Recreate, Shell, Logs, Adopt (an app Yard did not start) and Remove. The same on a phone, where the buttons are 40 px high. Each action is the job the side panel starts, and while one runs the buttons are off.
 * Used by: AppDetailPage.
 */
import type { App, AppAction } from '@/api';
import { ExternalLink, Play, RotateCcw, Square } from '@/icons/chrome';
import { useJob } from '@/lib/useJob';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { RowMenu } from '@/ui/RowMenu';
import { headerMenuItems, type HeaderMenuActions } from './headerMenuItems';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { openAddress } from './updates/routeText';

export function AppHeaderActions({ app, on }: { app: App; on: HeaderMenuActions }) {
  const mobile = useIsMobile();
  const routes = useUpdatesStore((s) => s.routes?.[app.slug]);
  const available = useUpdatesStore((s) => s.states[app.slug]?.available) ?? app.updateAvailable ?? false;
  const rollback = useUpdatesStore((s) => Boolean(s.history[app.slug]?.some((r) => r.canRollback)));
  const run = useJobsStore((s) => s.actions[app.slug]);
  const { job } = useJob(run?.jobId ?? null);
  const busy = Boolean(run && !run.error && (!job || job.status === 'queued' || job.status === 'running'));
  const go = (action: AppAction) => void useJobsStore.getState().runAction(app.slug, action);
  const names = useUpdatesStore((s) => s.names);
  const href = openAddress(app, routes, names);
  const stopped = app.state === 'stopped' || !app.containers.some((c) => c.condition !== 'stopped');
  const size = mobile ? 'h-10' : '';

  return (
    <div className="flex flex-wrap items-center gap-2" data-testid="app-header-actions">
      {href ? (
        <a href={href} target="_blank" rel="noopener" className={`${CORAL_BUTTON} ${size}`}>
          Open
          <ExternalLink className="h-4 w-4" aria-hidden="true" />
          <span className="sr-only">{app.name} (new tab)</span>
        </a>
      ) : null}
      {stopped ? (
        <button type="button" className={`${OUTLINE_BUTTON} ${size}`} disabled={busy} onClick={() => go('start')}>
          <Play className="h-4 w-4" aria-hidden="true" />
          Start
        </button>
      ) : (
        <>
          <button type="button" className={`${OUTLINE_BUTTON} ${size}`} disabled={busy} onClick={() => go('stop')}>
            <Square className="h-4 w-4" aria-hidden="true" />
            Stop
          </button>
          <button type="button" className={`${OUTLINE_BUTTON} ${size}`} disabled={busy} onClick={() => go('restart')}>
            <RotateCcw className="h-4 w-4" aria-hidden="true" />
            Restart
          </button>
        </>
      )}
      <RowMenu label={`More actions for ${app.name}`} items={headerMenuItems(app, { rollback, review: available && app.managed, busy }, go, on)} />
    </div>
  );
}
