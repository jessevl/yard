/**
 * @file AppPanel.tsx
 * @description App detail's side panel: the coral Open button, the app's actions (start, stop, restart, recreate, shell, remove), where it is reachable (its route names, with switches for the Tailnet and Public ways in; its web port only when it has no route), the folders Drift can see (Drift only), its Storage (App data and Files with sizes, disks, backup words and the Move buttons), the backup jobs that cover it, and updates (version, what the last check found, the policy).
 * Used by: AppDetailPage, through the shell's side panel slot.
 */
import type { App, UpdatePolicy } from '@/api';
import { ArrowUp, ExternalLink, RotateCcw } from '@/icons/chrome';
import { CORAL_BUTTON, Segmented } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { AppActions } from './AppActions';
import { DatabaseAdminSection } from './DatabaseAdminSection';
import { LinkedFoldersSection } from './LinkedFoldersSection';
import { BackupsSection, ReachSection } from './AppPanelSections';
import { StorageSection } from './storage/StorageSection';
import { MediaSections } from './media/MediaSections';
import { isMediaId } from '@/icons/mediaMarks';
import { useUpdatesStore } from '@/stores/updatesStore';
import { UpdateBadge } from './updates/UpdateBadge';
import { POLICIES, policyText } from './updates/updateText';
import { openAddress } from './updates/routeText';

export function AppPanel({ app, onShell, onRemove }: { app: App; onShell: () => void; onRemove: () => void }) {
  const routes = useUpdatesStore((s) => s.routes?.[app.slug]);
  const state = useUpdatesStore((s) => s.states[app.slug]);
  const names = useUpdatesStore((s) => s.names);
  const href = openAddress(app, routes, names);
  const available = state?.available ?? app.updateAvailable ?? false;

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="app-panel">
      {href ? (
        <a href={href} target="_blank" rel="noreferrer" className={`${CORAL_BUTTON} h-11 w-full text-[15px]`}>
          Open {app.name}
          <ExternalLink className="h-4 w-4" aria-hidden="true" />
        </a>
      ) : null}
      <AppActions app={app} onShell={onShell} onRemove={onRemove} />

      <ReachSection app={app} />
      {isMediaId(app.slug) ? <MediaSections id={app.slug} /> : null}
      <DatabaseAdminSection app={app} />
      <LinkedFoldersSection app={app} />
      <StorageSection app={app} />
      <BackupsSection app={app} />

      <PanelSection title="Updates">
        <Property icon={RotateCcw} label="Version">
          <span className="font-mono text-[12px]">{app.version || '—'}</span>
        </Property>
        <Property icon={ArrowUp} label="Latest check">
          {available ? <UpdateBadge /> : state?.checkedAt ? <span>Up to date</span> : <span className="text-[12.5px] text-[var(--ink-2)]">Not checked yet</span>}
        </Property>
        {app.source ? (
          <Segmented label="Update policy" value={state?.policy ?? 'ask'} options={POLICIES.map((p) => ({ value: p.value, label: p.label }))} onChange={(next: UpdatePolicy) => void useUpdatesStore.getState().setPolicy(app.slug, next)} />
        ) : null}
        <PanelNote>{state ? policyText(state.policy) : 'Yard checks the registry daily and tells you when a new version is out.'} Update, check and the policy are on the Overview tab; earlier updates are in History.</PanelNote>
      </PanelSection>
    </div>
  );
}
