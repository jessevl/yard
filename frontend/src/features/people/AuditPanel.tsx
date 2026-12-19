/**
 * @file AuditPanel.tsx
 * @description One audit entry in the side panel: what was done, who did it and from where, when, what it touched and the recorded detail line by line. Passwords and keys are never in the log, so nothing here needs masking.
 * Used by: the Audit log page, through the shell's side panel slot.
 */
import type { AuditEntry } from '@/api';
import { Clock, Globe, Shield, Terminal } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { PanelSection, Property } from '@/ui/Property';
import { detailLines, who } from './auditText';

export function AuditPanel({ entry }: { entry: AuditEntry }) {
  const lines = detailLines(entry.detail);
  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="audit-panel">
      <PanelSection title="What happened">
        <Property icon={Terminal} label="Action">
          <span className="font-mono text-[12.5px]">{entry.action}</span>
        </Property>
        {entry.target ? (
          <Property icon={Shield} label="Target">
            <span className="break-all">{entry.target}</span>
          </Property>
        ) : null}
        <Property icon={Clock} label="When">
          <time dateTime={entry.created}>{formatDateTime(entry.created)}</time>
        </Property>
      </PanelSection>
      <PanelSection title="Who">
        <Property icon={Shield} label="Person">
          {who(entry)}
        </Property>
        {entry.ip ? (
          <Property icon={Globe} label="From">
            <span className="font-mono text-[12.5px]">{entry.ip}</span>
          </Property>
        ) : null}
      </PanelSection>
      {lines.length > 0 ? (
        <PanelSection title="Detail">
          <dl className="flex flex-col gap-1 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-2 text-[12.5px]">
            {lines.map(({ key, value }) => (
              <div key={key} className="flex gap-3">
                <dt className="w-24 flex-shrink-0 text-[var(--ink-2)]">{key}</dt>
                <dd className="min-w-0 break-all font-mono text-[var(--ink)]">{value}</dd>
              </div>
            ))}
          </dl>
        </PanelSection>
      ) : null}
    </div>
  );
}
