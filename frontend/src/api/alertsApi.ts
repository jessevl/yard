/**
 * @file alertsApi.ts
 * @description Alerts, the attention strip, acknowledging, and the notification settings with their test send (contract: docs/api/alerts.md).
 * Used by: the alerts store and the notification settings page, through `@/api`.
 */
import { pb } from './client';

export type AlertLevel = 'watch' | 'failed';

export interface Alert {
  id: string;
  rule: string;
  key: string;
  level: AlertLevel;
  title: string;
  detail: string;
  link: string;
  opened: string;
  resolved: string;
  notified: string;
  acked: string;
  ackedBy: string;
}

export interface AlertEvent {
  action: 'opened' | 'updated' | 'resolved' | 'acked';
  alert: Alert;
}

type AlertState = 'open' | 'resolved' | 'all';

export async function listAlerts(state: AlertState, limit = 50): Promise<Alert[]> {
  return pb.send<Alert[]>('/api/yard/alerts', { method: 'GET', query: { state, limit } });
}

export async function getAttention(): Promise<Alert[]> {
  return pb.send<Alert[]>('/api/yard/attention', { method: 'GET' });
}

export async function ackAlert(id: string): Promise<Alert> {
  return pb.send<Alert>(`/api/yard/alerts/${encodeURIComponent(id)}/ack`, { method: 'POST' });
}

export interface AlertRule {
  key: string;
  name: string;
  enabled: boolean;
  /** Percentages and the like, by name; empty for rules without any. */
  thresholds: Record<string, number>;
  forSeconds: number;
}

export type AlertRuleEdit = Partial<Pick<AlertRule, 'enabled' | 'thresholds' | 'forSeconds'>> & { key: string };

export async function listAlertRules(): Promise<AlertRule[]> {
  return pb.send<AlertRule[]>('/api/yard/alert-rules', { method: 'GET' });
}

export async function saveAlertRules(edits: AlertRuleEdit[]): Promise<AlertRule[]> {
  return pb.send<AlertRule[]>('/api/yard/alert-rules', { method: 'PUT', body: edits });
}

export interface QuietTime {
  enabled: boolean;
  start: string;
  end: string;
  urgent: boolean;
}

/**
 * The settings as the server sends them. Secrets come back as `********` (stored) or `""` (none).
 * The index signatures keep fields this build does not know, so a save sends them back unchanged.
 */
export interface NotificationSettings {
  email: { enabled: boolean; recipients: string[]; quiet: QuietTime; [extra: string]: unknown };
  ntfy: { enabled: boolean; server: string; topic: string; token: string; clearToken?: boolean; quiet: QuietTime; [extra: string]: unknown };
  webhook?: { enabled: boolean; url: string; secret: string; clearSecret?: boolean; quiet: QuietTime; [extra: string]: unknown };
  smtp?: {
    host: string;
    port: number;
    tls: 'starttls' | 'tls';
    username: string;
    password: string;
    clearPassword?: boolean;
    fromAddress: string;
    fromName: string;
    [extra: string]: unknown;
  };
  notifyResolved: boolean;
  smtpReady?: boolean;
  [extra: string]: unknown;
}

export type TestResults = Record<string, { ok: boolean; error?: string }>;

export async function getNotificationSettings(): Promise<NotificationSettings> {
  return pb.send<NotificationSettings>('/api/yard/settings/notifications', { method: 'GET' });
}

export async function saveNotificationSettings(settings: NotificationSettings): Promise<NotificationSettings> {
  return pb.send<NotificationSettings>('/api/yard/settings/notifications', { method: 'PUT', body: settings });
}

/** Sends a test on every channel that is on. With `draft` (the form as typed) the unsaved values are tested and nothing is saved. */
export async function testNotifications(draft?: NotificationSettings): Promise<TestResults> {
  return pb.send<TestResults>('/api/yard/settings/notifications/test', draft ? { method: 'POST', body: draft } : { method: 'POST' });
}
