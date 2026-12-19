/**
 * @file MediaGroup.tsx
 * @description The Media group of the Pre-built apps page: every media app is its own row. An installed one shows its state and Open; one that is not installed gets a tick box and its one line. "Set up N apps" starts the setup sheet. After a setup starts, the progress list shows here until it is closed.
 * Used by: PrebuiltPage.
 */
import { useEffect, useId, useState } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import type { PrebuiltEntry } from '@/api';
import { ExternalLink } from '@/icons/chrome';
import { placementLine, prebuiltStatus } from '@/lib/prebuiltText';
import { useMediaStore } from '@/stores/mediaStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { PrebuiltRow } from '@/ui/PrebuiltRow';
import { primaryRoute, routeUrl, routeWorks } from '../updates/routeText';
import { MediaProgress } from './MediaProgress';
import { MediaSetupSheet } from './MediaSetupSheet';

export function MediaGroup({ entries }: { entries: PrebuiltEntry[] }) {
  const overrides = useMediaStore((s) => s.overrides);
  const started = useMediaStore((s) => s.started);
  const isTicked = useMediaStore((s) => s.isTicked);
  const routes = useUpdatesStore((s) => s.routes);
  const names = useUpdatesStore((s) => s.names);
  const [sheet, setSheet] = useState(false);
  const noteId = useId();
  useEffect(() => {
    if (routes === null) void useUpdatesStore.getState().loadRoutes();
  }, [routes]);

  const installed = entries.filter((e) => e.state !== 'not-installed');
  // The choice follows the overrides; reading them here re-renders the group when a box changes.
  const ticked = entries.filter((e) => e.state === 'not-installed' && (overrides[e.id] ?? isTicked(e.id))).map((e) => e.id);
  const note = ticked.length === 0 ? 'Tick the apps you want and Yard sets them up.' : 'Nothing changes on your server until you press Set up.';
  const label = `Set up ${ticked.length} ${ticked.length === 1 ? 'app' : 'apps'}`;

  return (
    <section aria-labelledby="prebuilt-media" className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-4 pb-3 pt-3.5">
      <h2 id="prebuilt-media" className="text-[15px] font-semibold text-[var(--ink)]">
        Media
      </h2>
      <p className="text-[12.5px] text-[var(--ink-2)]">Pick the apps you want. Yard sets each one up and gives it the shared folders.</p>
      <ul className="mt-2 flex flex-col">
        {installed.map((e) => {
          const route = primaryRoute(routes?.[e.id]?.filter((r) => routeWorks(r, names)));
          return (
            <PrebuiltRow
              key={e.id}
              id={e.id}
              name={e.name}
              summary={e.summary}
              status={prebuiltStatus(e.state, e.waitingFor)}
              placement={placementLine(e.placement)}
              action={
                <div className="flex items-center gap-2">
                  {e.state === 'running' && route ? (
                    <a href={routeUrl(route)} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON} aria-label={`Open ${e.name}`}>
                      Open
                      <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                    </a>
                  ) : null}
                  <AppLink href={`/apps/${e.id}`} className={OUTLINE_BUTTON} aria-label={`Details of ${e.name}`}>
                    Details
                  </AppLink>
                </div>
              }
            />
          );
        })}
        {entries
          .filter((e) => e.state === 'not-installed')
          .map((e) => {
            const on = ticked.includes(e.id);
            return (
              <PrebuiltRow
                key={e.id}
                id={e.id}
                name={e.name}
                summary={e.summary}
                hideState
                lead={
                  <input
                    type="checkbox"
                    checked={on}
                    onChange={(event) => useMediaStore.getState().setTicked(e.id, event.target.checked)}
                    aria-label={`Add ${e.name}`}
                    className="h-[18px] w-[18px] flex-shrink-0 accent-[var(--coral-strong)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
                  />
                }
                action={on ? <span className="text-[13px] text-[var(--ink-2)]">Will be added</span> : null}
              />
            );
          })}
      </ul>
      {entries.some((e) => e.state === 'not-installed') ? (
        <div className="mt-1 flex flex-wrap items-center justify-between gap-3 border-t border-[var(--line)] pt-3">
          <p id={noteId} className="min-w-0 flex-[1_1_260px] text-[13px] text-[var(--ink)]">
            {note}
          </p>
          <button type="button" className={CORAL_BUTTON} disabled={ticked.length === 0} aria-describedby={noteId} onClick={() => setSheet(true)}>
            {label}
          </button>
        </div>
      ) : null}
      {sheet ? <MediaSetupSheet apps={ticked} entries={entries} onClose={() => setSheet(false)} /> : null}
      {started ? <MediaProgress started={started} onClose={() => useMediaStore.getState().dismissProgress()} /> : null}
    </section>
  );
}
