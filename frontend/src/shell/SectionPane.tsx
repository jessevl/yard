/**
 * @file SectionPane.tsx
 * @description The pane next to the rail: its pages as flat link rows with their line icons (Overview: Overview, Alerts, Activity, Resources), a kicker over a group (Apps: Docker) and a count at the end of a row when the section has one. The current page is Drift's current tree row: a coral-soft fill, coral ink and a hairline ring.
 * Host is Yard's settings, so its pane is Frameer's settings kit's (the same as Drift's and Reel's Settings): the search box, then the pages under their group kickers (Server, Yard, Tools) with plain icons and the updates waiting beside Updates; while the box has text the matching settings replace them. In the phone's drawer it is the kit's phone list: the groups as cards of rows with neutral icon tiles.
 * The section's name is not drawn here: `SectionPaneHeading` is AppFrame's `paneHeading`, the row at the top of the pane in line with the docked bar (docked and floating). On a phone the drawer's own title names the section.
 * Based on drift@62684fe:frontend/src/app/shell/panes/PaneParts.tsx (PaneFrame) and tree/Tree.tsx (the row look); Yard's panes have no "+" yet, as nothing can be added.
 * Used by: the app shell (docked, floating and in the phone's drawer; the heading on desktop only).
 */
import { useLocation } from '@tanstack/react-router';
import { LineIcon } from '@/icons/LineIcon';
import { AppLink } from '@frameer/shell/AppLink';
import { PaneHeading } from '@frameer/shell/parts';
import { getSection, pageOfPath, PAGES, type SectionId } from './sections';
import { usePaneCounts, WARN_COUNTS } from './usePaneCounts';
import { PhoneSettingsList, SettingsNav, type SettingsBadge } from '@frameer/settings';
import { HOST_GROUPS, HOST_LABELS, HOST_SETTING_ENTRIES, hostHref, type HostPageId } from './settingsPages';

const ROW = 'icon-hv flex h-[var(--tree-row-h)] min-w-0 items-center gap-[9px] rounded-[var(--radius-tree)] px-2 text-left text-sm outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';
const CURRENT = 'bg-[var(--coral-soft)] font-medium text-[var(--coral-ink)] shadow-[inset_0_0_0_1px_var(--coral-line)]';

/** The pane's heading, drawn by AppFrame in line with the docked bar: the section's name. Yard's panes have no actions yet. */
export function SectionPaneHeading({ section }: { section: SectionId }) {
  return <PaneHeading title={getSection(section).label} />;
}

/** Host's pane: the settings kit's list with search (the phone's list in the drawer). */
function HostSettingsPane({ phone }: { phone: boolean }) {
  const updates = usePaneCounts('host').host;
  const badges: Partial<Record<HostPageId, SettingsBadge>> = updates ? { host: { count: updates, label: `${updates} ${updates === 1 ? 'update' : 'updates'} waiting` } } : {};
  const props = { groups: HOST_GROUPS, entries: HOST_SETTING_ENTRIES, labels: HOST_LABELS, href: hostHref, badges };
  if (phone) {
    return (
      <div className="px-1 pb-4" data-testid="pane">
        <PhoneSettingsList {...props} />
      </div>
    );
  }
  return (
    <div className="flex h-full w-full flex-col px-2.5 pb-3 pt-2.5 [--icon-bg:var(--paper-2)]" data-testid="pane">
      <SettingsNav {...props} />
    </div>
  );
}

export function SectionPane({ section, phone = false }: { section: SectionId; phone?: boolean }) {
  if (section === 'host') return <HostSettingsPane phone={phone} />;
  return <PagesPane section={section} />;
}

function PagesPane({ section }: { section: SectionId }) {
  const { pathname } = useLocation();
  const def = getSection(section);
  const current = pageOfPath(pathname);
  const counts = usePaneCounts(section);

  return (
    <div className="flex h-full w-full flex-col px-2.5 pb-3 pt-2.5 [--icon-bg:var(--paper-2)]" data-testid="pane">
      <nav aria-label={def.label} className="-mx-2.5 min-h-0 flex-1 overflow-y-auto px-2.5 py-0.5">
        <ul className="flex flex-col gap-0.5">
          {def.pages.map((id) => {
            const page = PAGES[id];
            const on = id === current;
            const count = counts[id];
            return (
              <li key={id} className="flex flex-col">
                {page.kicker ? <h3 className="px-2 pb-1 pt-3.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{page.kicker}</h3> : null}
                <AppLink href={page.to} aria-current={on ? 'page' : undefined} className={`${ROW} ${on ? CURRENT : 'text-[var(--ink)] hover:bg-[var(--hover)]'}`}>
                  <LineIcon name={page.line} size={18} className="flex-shrink-0" />
                  <span className="min-w-0 flex-1 truncate">{page.paneLabel ?? page.label}</span>
                  {count !== undefined ? (
                    WARN_COUNTS.includes(id) ? (
                      <span className="rounded-full px-1.5 text-xs font-semibold tabular-nums" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
                        {count}
                        <span className="sr-only"> need a look</span>
                      </span>
                    ) : (
                      <span className="text-xs tabular-nums text-[var(--ink-2)]">{count}</span>
                    )
                  ) : null}
                </AppLink>
              </li>
            );
          })}
        </ul>
      </nav>
    </div>
  );
}
