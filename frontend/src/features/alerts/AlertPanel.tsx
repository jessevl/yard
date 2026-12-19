/**
 * @file AlertPanel.tsx
 * @description One alert in the side panel: its level, what it is about and why, since when, whether a notification went out, who acknowledged it and when, the rule that opened it and a link to the screen that fixes it. Acknowledge takes an open alert off the attention strip.
 * Used by: the Alerts page, through the shell's side panel slot.
 */
import { useState } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import type { Alert } from '@/api';
import { Bell, Check, Clock, Send, Shield } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { linkHref } from '@/lib/links';
import { useAlertsStore } from '@/stores/alertsStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { alertStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { ruleName } from './alertText';

export function AlertPanel({ alert }: { alert: Alert }) {
  const acknowledge = useAlertsStore((s) => s.acknowledge);
  const [busy, setBusy] = useState(false);
  const resolved = Boolean(alert.resolved);
  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="alert-panel">
      <div className="flex flex-wrap items-center gap-2">
        <StatusChip status={alertStatus(alert.level, resolved)} />
        <span className="font-mono text-xs text-[var(--ink-2)]">{alert.key}</span>
      </div>
      <p className="text-[14px] font-[550] text-[var(--ink)]">{alert.title}</p>
      {alert.detail ? <p className="text-[13px] text-[var(--ink)]">{alert.detail}</p> : null}
      <div className="flex flex-wrap gap-2">
        {alert.link ? (
          <AppLink href={linkHref(alert.link)} className={OUTLINE_BUTTON}>
            Open it
          </AppLink>
        ) : null}
        {!resolved && !alert.acked ? (
          <button
            type="button"
            className={OUTLINE_BUTTON}
            disabled={busy}
            onClick={() => {
              setBusy(true);
              void acknowledge(alert.id).finally(() => setBusy(false));
            }}
          >
            <Check className="h-4 w-4" aria-hidden="true" />
            Acknowledge
          </button>
        ) : null}
      </div>
      <PanelSection title="History">
        <Property icon={Clock} label="Opened">
          <time dateTime={alert.opened}>{formatDateTime(alert.opened)}</time>
        </Property>
        {resolved ? (
          <Property icon={Check} label="Resolved">
            <time dateTime={alert.resolved}>{formatDateTime(alert.resolved)}</time>
          </Property>
        ) : null}
        <Property icon={Send} label="Notified">
          {alert.notified ? <time dateTime={alert.notified}>{formatDateTime(alert.notified)}</time> : resolved ? 'Never sent' : 'Not sent yet'}
        </Property>
        <Property icon={Bell} label="Acknowledged">
          {alert.acked ? <time dateTime={alert.acked}>{formatDateTime(alert.acked)}</time> : 'No'}
        </Property>
      </PanelSection>
      <PanelSection title="Rule">
        <Property icon={Shield} label="Opened by">
          {ruleName(alert.rule)}
        </Property>
      </PanelSection>
      <PanelNote>Acknowledging keeps the alert open here but takes it off the attention strip. If it gets worse, it comes back. Where alerts are sent is set under Host, Notifications.</PanelNote>
    </div>
  );
}
