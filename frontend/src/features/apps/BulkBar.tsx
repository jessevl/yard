/**
 * @file BulkBar.tsx
 * @description The bar over the Apps list while apps are ticked (on a phone a bar over the tab bar, with Cancel): how many, Start, Stop, Restart and Update, and Clear. Each button acts on the ticked apps it makes sense for (Start on stopped ones, Stop and Restart on running ones, Update on those with a newer image) and says how many that is. Stop, Restart and Update ask first and name the apps. Every action is the job the app's own page starts (`app.<action>`, `apps/<slug>/update`), one per app; the answer is a line here and each row follows its app's topic.
 * Used by: AppsPage.
 */
import { useState } from 'react';
import type { App } from '@/api';
import { Play, RotateCcw, Square, ArrowUp } from '@/icons/chrome';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { bulkTargets, type Bulk } from './bulkTargets';

const WORDS: Record<Bulk, { label: string; doing: string; ask: boolean }> = {
  start: { label: 'Start', doing: 'Starting', ask: false },
  stop: { label: 'Stop', doing: 'Stopping', ask: true },
  restart: { label: 'Restart', doing: 'Restarting', ask: true },
  recreate: { label: 'Recreate', doing: 'Recreating', ask: true },
  update: { label: 'Update', doing: 'Updating', ask: true },
};

const ICONS = { start: Play, stop: Square, restart: RotateCcw, update: ArrowUp } as const;

/** "(Jellyfin is already stopped)": the ticked apps the action leaves alone, said in the dialog's title so the count is not a surprise. */
function skippedNote(action: Bulk, apps: readonly App[], targets: readonly App[]): string {
  const left = apps.filter((a) => !targets.includes(a));
  if (left.length === 0 || targets.length === 0) return '';
  const word = action === 'update' ? 'up to date or not managed by Yard' : action === 'start' ? 'already running' : 'already stopped';
  const names = left.length <= 2 ? left.map((a) => a.name).join(' and ') : `${left.length} apps`;
  return ` (${names} ${left.length === 1 ? 'is' : 'are'} ${word})`;
}

/** `sheet` is the phone's form: a bar over the tab bar, with Cancel instead of Clear. */
export function BulkBar({ apps, onClear, sheet = false }: { apps: readonly App[]; onClear: () => void; sheet?: boolean }) {
  const [asking, setAsking] = useState<Bulk | null>(null);
  const [said, setSaid] = useState<string | null>(null);

  const run = async (action: Bulk) => {
    const targets = bulkTargets(apps, action);
    for (const app of targets) {
      if (action === 'update') await useUpdatesStore.getState().start(app.slug);
      else await useJobsStore.getState().runAction(app.slug, action);
    }
    const failed = targets.filter((a) => useJobsStore.getState().actions[a.slug]?.error).length;
    setSaid(failed ? `${WORDS[action].doing} ${targets.length - failed} of ${targets.length}; ${failed} could not start. Open an app to see why.` : `${WORDS[action].doing} ${targets.length} ${targets.length === 1 ? 'app' : 'apps'}.`);
  };
  const press = (action: Bulk) => (WORDS[action].ask ? setAsking(action) : void run(action));
  const ask = asking ? bulkTargets(apps, asking) : [];

  return (
    <div role="toolbar" aria-label="Actions for the ticked apps" data-testid="bulk-bar" className={`flex flex-wrap items-center gap-2 rounded-[var(--radius-list)] border border-[var(--coral-line)] px-3.5 py-2 ${sheet ? 'fixed inset-x-3.5 bottom-[calc(96px+var(--safe-area-bottom))] z-[45] bg-[var(--paper)] shadow-[var(--shadow-float)]' : 'bg-[var(--coral-soft)]'}`}>
      <b className="mr-1 text-[13px] font-semibold text-[var(--ink)]">{apps.length} selected</b>
      {(['start', 'stop', 'restart', 'update'] as const).map((action) => {
        const n = bulkTargets(apps, action).length;
        const Icon = ICONS[action];
        return (
          <button key={action} type="button" className={OUTLINE_BUTTON} disabled={n === 0} onClick={() => press(action)} title={n === 0 ? `None of the ticked apps needs this` : undefined}>
            <Icon className="h-4 w-4" aria-hidden="true" />
            {WORDS[action].label}
            <span className="tabular-nums text-[var(--ink-2)]">{n}</span>
          </button>
        );
      })}
      <button type="button" className="ml-auto rounded-md px-1 text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={onClear}>
        {sheet ? 'Cancel' : 'Clear'}
      </button>
      <p role="status" className="basis-full text-[12.5px] text-[var(--ink-2)] empty:hidden">
        {said}
      </p>
      {asking ? (
        <ConfirmDialog
          title={`${WORDS[asking].label} ${ask.length} ${ask.length === 1 ? 'app' : 'apps'}${skippedNote(asking, apps, ask)}`}
          actionLabel={`${WORDS[asking].label} ${ask.length}`}
          onConfirm={async () => {
            await run(asking);
            return null;
          }}
          onClose={() => setAsking(null)}
        >
          <p>
            {asking === 'update' ? 'Yard updates these now, each as its own job. Each app is backed up first when a destination is set up, and goes back to its old images if it does not come up healthy.' : asking === 'stop' ? 'These apps stop and stay stopped until you start them.' : 'These apps restart one after the other; each is briefly unavailable.'}
          </p>
          <ul className="list-disc pl-5">
            {ask.map((app) => (
              <li key={app.slug}>{app.name}</li>
            ))}
          </ul>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}
