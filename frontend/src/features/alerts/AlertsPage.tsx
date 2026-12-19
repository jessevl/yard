/**
 * @file AlertsPage.tsx
 * @description Alerts: the open alerts, failed first, then the resolved ones, and the rules that open them. Every row opens in the side panel: an alert shows its history and Acknowledge, a rule lets a person switch it off or change its thresholds. It follows the `alerts` topic while open. Where alerts are sent is set under Host › Notifications.
 * Used by: the /alerts route.
 */
import { useEffect, useState } from 'react';
import type { Alert, AlertEvent, AlertRule } from '@/api';
import { Check } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useTopic } from '@/lib/useTopic';
import { AppLink } from '@frameer/shell/AppLink';
import { PanelContent } from '@frameer/shell/StageParts';
import { attentionOrder, useAlertsStore } from '@/stores/alertsStore';
import { Card, CardHeader } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { useSettled } from '@/ui/useSettled';
import { ErrorLine, Page, PageHeader, PageSkeleton } from '@/ui/Page';
import { alertStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { AlertPanel } from './AlertPanel';
import { ruleHelp, ruleName, ruleSummary } from './alertText';
import { RulePanel } from './RulePanel';

const ALERT_COLUMNS = '110px minmax(0,1fr) 150px 140px';
const RULE_COLUMNS = 'minmax(0,1.4fr) minmax(0,1fr) 100px';

function AlertRows({ alerts, selected, onOpen }: { alerts: Alert[]; selected: string | null; onOpen: (id: string) => void }) {
  const acknowledge = useAlertsStore((s) => s.acknowledge);
  const [busy, setBusy] = useState<string | null>(null);
  const mobile = useIsMobile();
  const ackButton = (alert: Alert) => (
    <button
      type="button"
      className={`${OUTLINE_BUTTON} h-7`}
      disabled={busy === alert.id}
      aria-label={`Acknowledge: ${alert.title}`}
      onClick={() => {
        setBusy(alert.id);
        void acknowledge(alert.id).finally(() => setBusy(null));
      }}
    >
      <Check className="h-4 w-4" aria-hidden="true" />
      Acknowledge
    </button>
  );
  if (mobile) {
    // One column on a phone: the level, the words, the time and the action stack, so nothing scrolls sideways out of reach.
    return (
      <Table label="Alerts" columns="minmax(0,1fr)" headers={['Alert']} minWidth={0} hideHeader>
        {alerts.map((alert) => {
          const resolved = Boolean(alert.resolved);
          return (
            <Row key={alert.id} selected={alert.id === selected} onOpen={() => onOpen(alert.id)} testId={`alert-${alert.id}`}>
              <Cell className="flex flex-col items-start gap-1.5 py-2">
                <StatusChip status={alertStatus(alert.level, resolved)} />
                <button type="button" onClick={() => onOpen(alert.id)} className="rounded-sm text-left font-[550] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                  {alert.title}
                </button>
                {alert.detail ? <span className="line-clamp-3 text-xs text-[var(--ink-2)]">{alert.detail}</span> : null}
                <time dateTime={alert.opened} className="text-xs text-[var(--ink-2)]">
                  {formatDateTime(alert.opened)}
                </time>
                {!resolved && !alert.acked ? ackButton(alert) : alert.acked && !resolved ? <span className="text-xs text-[var(--ink-2)]">Acknowledged</span> : null}
              </Cell>
            </Row>
          );
        })}
      </Table>
    );
  }
  return (
    <Table label="Alerts" columns={ALERT_COLUMNS} headers={['Level', 'Alert', 'Opened', '']} minWidth={640}>
      {alerts.map((alert) => {
        const resolved = Boolean(alert.resolved);
        return (
          <Row key={alert.id} selected={alert.id === selected} onOpen={() => onOpen(alert.id)} testId={`alert-${alert.id}`}>
            <Cell>
              <StatusChip status={alertStatus(alert.level, resolved)} />
            </Cell>
            <Cell>
              <button type="button" onClick={() => onOpen(alert.id)} className="max-w-full truncate rounded-sm text-left font-[550] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {alert.title}
              </button>
              {alert.detail ? <span className="line-clamp-2 block text-xs text-[var(--ink-2)]">{alert.detail}</span> : null}
            </Cell>
            <Cell className="text-xs text-[var(--ink-2)]">
              <time dateTime={alert.opened}>{formatDateTime(alert.opened)}</time>
            </Cell>
            <Cell className="text-right">
              {!resolved && !alert.acked ? ackButton(alert) : alert.acked && !resolved ? <span className="text-xs text-[var(--ink-2)]">Acknowledged</span> : null}
            </Cell>
          </Row>
        );
      })}
    </Table>
  );
}

function RuleRows({ rules, selected, onOpen }: { rules: AlertRule[]; selected: string | null; onOpen: (key: string) => void }) {
  const mobile = useIsMobile();
  if (mobile) {
    // The rule, its numbers under it and On or Off at the end: one line of reading each, nothing cut off or scrolled away.
    return (
      <Table label="Alert rules" columns="minmax(0,1fr) 28px" headers={['Rule', 'Status']} minWidth={0} hideHeader>
        {rules.map((rule) => (
          <Row key={rule.key} muted={!rule.enabled} selected={rule.key === selected} onOpen={() => onOpen(rule.key)} testId={`rule-${rule.key}`}>
            <Cell className="py-1.5">
              <button type="button" onClick={() => onOpen(rule.key)} className="block max-w-full rounded-sm text-left font-[550] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {ruleName(rule.key)}
              </button>
              <span className="line-clamp-2 block text-xs text-[var(--ink-2)]">{ruleSummary(rule.thresholds, rule.forSeconds) || ruleHelp(rule.key) || '—'}</span>
            </Cell>
            <Cell className="text-xs text-[var(--ink-2)]">{rule.enabled ? 'On' : 'Off'}</Cell>
          </Row>
        ))}
      </Table>
    );
  }
  return (
    <Table label="Alert rules" columns={RULE_COLUMNS} headers={['Rule', 'Numbers', 'Status']} minWidth={520}>
      {rules.map((rule) => (
        <Row key={rule.key} muted={!rule.enabled} selected={rule.key === selected} onOpen={() => onOpen(rule.key)} testId={`rule-${rule.key}`}>
          <NameCell title={ruleName(rule.key)} onOpen={() => onOpen(rule.key)} />
          <Cell className="truncate text-xs text-[var(--ink-2)]">{ruleSummary(rule.thresholds, rule.forSeconds) || ruleHelp(rule.key) || '—'}</Cell>
          <Cell>{rule.enabled ? 'On' : 'Off'}</Cell>
        </Row>
      ))}
    </Table>
  );
}

export function AlertsPage() {
  const open = useAlertsStore((s) => s.open);
  const resolved = useAlertsStore((s) => s.resolved);
  const rules = useAlertsStore((s) => s.rules);
  const loaded = useAlertsStore((s) => s.loaded);
  const error = useAlertsStore((s) => s.error);
  const { id, select } = useSelectedRow();
  const settled = useSettled((loaded && rules.length > 0) || Boolean(error));
  useEffect(() => {
    void useAlertsStore.getState().loadAll();
    void useAlertsStore.getState().loadRules();
  }, []);
  useTopic<AlertEvent>('alerts', (event) => useAlertsStore.getState().applyEvent(event));
  const sorted = [...open].sort(attentionOrder);
  const unacked = open.filter((alert) => !alert.acked).length;
  const currentAlert = [...open, ...resolved].find((alert) => alert.id === id);
  const currentRule = currentAlert ? undefined : rules.find((rule) => rule.key === id);

  return (
    <Page testId="alerts-page">
      <PageHeader
        title="Alerts"
        sub={loaded ? `${open.length} open${unacked !== open.length ? ` · ${unacked} not acknowledged` : ''} · ${resolved.length} resolved` : 'Reading the alerts…'}
        actions={
          <AppLink href="/host/notifications" className={OUTLINE_BUTTON}>
            Notifications
          </AppLink>
        }
      />
      <ErrorLine message={error} />
      {!settled ? <PageSkeleton rows={[285, 199, 519]} label="Reading the alerts…" /> : null}
      {settled ? (
        <>
      <Card label="Open">
        <CardHeader title="Open" meta="Acknowledging takes an alert off the attention strip; it stays here until it clears." />
        {sorted.length === 0 ? (
          <EmptyState kind="clear" size="compact" title={loaded ? 'Nothing needs you' : undefined}>
            {loaded ? 'Yard watches containers, disk space and memory, and opens an alert here when one needs a person.' : 'Reading the alerts…'}
          </EmptyState>
        ) : (
          <AlertRows alerts={sorted} selected={id} onOpen={select} />
        )}
      </Card>
      <Card label="Resolved">
        <CardHeader title="Resolved" />
        {resolved.length === 0 ? (
          <EmptyState kind="recent" size="compact">
            Alerts that cleared show here.
          </EmptyState>
        ) : (
          <AlertRows alerts={resolved} selected={id} onOpen={select} />
        )}
      </Card>
      <Card label="Rules">
        <CardHeader title="Rules" meta="What opens an alert. Open a rule to switch it off or change its numbers." />
        {rules.length === 0 ? (
          <p className="text-[13px] text-[var(--ink-2)]">{loaded ? 'No rules were returned.' : 'Reading the rules…'}</p>
        ) : (
          <RuleRows rules={rules} selected={id} onOpen={select} />
        )}
      </Card>
        </>
      ) : null}
      {currentAlert ? (
        <PanelContent title="Alert">
          <AlertPanel alert={currentAlert} />
        </PanelContent>
      ) : currentRule ? (
        <PanelContent title="Rule">
          <RulePanel key={`${currentRule.key}-${currentRule.enabled}-${currentRule.forSeconds}-${JSON.stringify(currentRule.thresholds)}`} rule={currentRule} />
        </PanelContent>
      ) : null}
    </Page>
  );
}
