/**
 * @file AttentionStrip.tsx
 * @description The things that need you: open alerts nobody has acknowledged, in one orange panel with a row each: a status word, the sentence and its own action (open the app's logs for a container, see the disk for a disk, else Review, which leads where the alert's link points). On a phone it is a card with one tappable row per problem. Nothing shows when nothing needs a person.
 * Used by: OverviewPage.
 */
import type { Alert } from '@/api';
import { AlertTriangle, ChevronRight } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { alertStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { alertAction } from './alertAction';
import { wordTone } from './statusTone';

const WORD = { failed: 'Failed', watch: 'Check' } as const;

export function AttentionStrip({ alerts, compact = false }: { alerts: readonly Alert[]; compact?: boolean }) {
  if (alerts.length === 0) return null;

  if (compact) {
    return (
      <section aria-label="Needs attention" className="flex flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-1.5" data-testid="attention">
        {alerts.map((alert, index) => {
          const action = alertAction(alert);
          return (
            <AppLink
              key={alert.id}
              href={action.href}
              aria-label={`${action.label}: ${alert.title}`}
              className={`flex min-h-11 items-center gap-3 rounded-md py-2.5 text-[13.5px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${index ? 'border-t border-[var(--line)]' : ''}`}
            >
              <StatusChip status={alertStatus(alert.level)} iconOnly />
              <span className="min-w-0 flex-1">{alert.title}</span>
              <span className="flex flex-shrink-0 items-center gap-0.5 text-[12.5px] font-medium text-[var(--ink-2)]">
                {action.label}
                <ChevronRight className="h-4 w-4 text-[var(--ink-3)]" aria-hidden="true" />
              </span>
            </AppLink>
          );
        })}
      </section>
    );
  }

  const title = alerts.length === 1 ? '1 thing needs you' : `${alerts.length} things need you`;
  return (
    <section
      aria-label="Needs attention"
      data-testid="attention"
      className="flex flex-col rounded-[var(--radius-list)] px-[18px] py-3.5"
      style={{ background: 'var(--hue-orange-fill)', color: 'var(--ink)' }}
    >
      <h2 className="flex items-center gap-2.5 pb-2.5 text-[14px] font-semibold" style={{ color: 'var(--hue-orange-ink)' }}>
        <AlertTriangle className="h-4 w-4" aria-hidden="true" />
        {title}
      </h2>
      <ul className="flex flex-col">
        {alerts.map((alert) => {
          const action = alertAction(alert);
          const status = alertStatus(alert.level);
          return (
            <li
              key={alert.id}
              className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t py-2.5 text-[13.5px]"
              style={{
                borderColor: 'color-mix(in srgb, var(--hue-orange-ink) 18%, transparent)',
              }}
            >
              <span className="w-[88px] flex-shrink-0">
                <StatusWord tone={wordTone(status)}>{WORD[alert.level]}</StatusWord>
              </span>
              <span className="min-w-0 flex-[1_1_260px]">
                <b className="font-semibold">{alert.title}</b>
                {alert.detail ? <span> · {alert.detail}</span> : null}
              </span>
              <AppLink href={action.href} className={`${OUTLINE_BUTTON} h-7`} aria-label={`${action.label}: ${alert.title}`}>
                {action.label}
              </AppLink>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
