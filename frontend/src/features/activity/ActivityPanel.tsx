/**
 * @file ActivityPanel.tsx
 * @description One activity entry in the side panel: its level, what happened, the detail, when it first happened and last repeated, how often, who did it, the kind and a link to the screen it concerns.
 * Used by: the Activity page, through the shell's side panel slot.
 */
import { AppLink } from '@frameer/shell/AppLink';
import type { ActivityEntry } from '@/api';
import { Clock, RefreshCw, Shield, Terminal } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { linkHref } from '@/lib/links';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelSection, Property } from '@/ui/Property';
import { activityStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { actorLabel } from './activityText';

export function ActivityPanel({ entry }: { entry: ActivityEntry }) {
  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="activity-panel">
      <div className="flex flex-wrap items-center gap-2">
        <StatusChip status={activityStatus(entry.level)} />
      </div>
      <p className="text-[14px] font-[550] text-[var(--ink)]">{entry.title}</p>
      {entry.detail ? <p className="text-[13px] text-[var(--ink)]">{entry.detail}</p> : null}
      {entry.link ? (
        <AppLink href={linkHref(entry.link)} className={`${OUTLINE_BUTTON} self-start`}>
          Open it
        </AppLink>
      ) : null}
      <PanelSection title="When and who">
        <Property icon={Clock} label="First seen">
          <time dateTime={entry.created}>{formatDateTime(entry.created)}</time>
        </Property>
        {entry.count > 1 ? (
          <>
            <Property icon={RefreshCw} label="Happened">
              {entry.count} times
            </Property>
            <Property icon={Clock} label="Last time">
              <time dateTime={entry.updated}>{formatDateTime(entry.updated)}</time>
            </Property>
          </>
        ) : null}
        <Property icon={Shield} label="By">
          {actorLabel(entry.actor)}
        </Property>
        <Property icon={Terminal} label="Kind">
          <span className="font-mono text-[12.5px]">{entry.kind}</span>
        </Property>
      </PanelSection>
    </div>
  );
}
