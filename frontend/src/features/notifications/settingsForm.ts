/**
 * @file settingsForm.ts
 * @description The notification settings as a form, and back. Secrets (the ntfy token, the mail server's password, the webhook's secret) are never shown: the server sends `********` when one is stored, the form starts them empty, and an empty field sends `""`, which keeps the stored value; typing replaces it and "Remove" sends the channel's clear flag. The payload starts from what the server sent, so fields this build does not know go back unchanged, and `smtpReady` (read-only) is left out.
 * Used by: NotificationSettingsPage.
 */
import type { NotificationSettings, QuietTime } from '@/api';

export const MASK = '********';

export interface SecretField {
  /** What the person typed; empty keeps the stored value. */
  value: string;
  /** A value is stored on the server. */
  stored: boolean;
  /** The person asked to remove the stored value. */
  clear: boolean;
}

export interface SettingsForm {
  email: { enabled: boolean; recipients: string };
  smtp: { present: boolean; host: string; port: string; tls: 'starttls' | 'tls'; username: string; password: SecretField; fromAddress: string; fromName: string };
  ntfy: { enabled: boolean; server: string; topic: string; token: SecretField };
  webhook: { present: boolean; enabled: boolean; url: string; secret: SecretField };
  /** Quiet hours, set once; every channel gets the same (the backend keeps one per channel). */
  quiet: QuietTime;
  notifyResolved: boolean;
}

const QUIET: QuietTime = { enabled: false, start: '22:00', end: '07:00', urgent: false };

function secret(value: string | undefined): SecretField {
  return { value: '', stored: Boolean(value), clear: false };
}

/** The one quiet time: the first channel that has it on, else the e-mail's. */
function quietOf(settings: NotificationSettings): QuietTime {
  const all = [settings.email.quiet, settings.ntfy.quiet, settings.webhook?.quiet];
  return { ...QUIET, ...(all.find((q) => q?.enabled) ?? settings.email.quiet) };
}

export function toForm(settings: NotificationSettings): SettingsForm {
  const smtp = settings.smtp;
  const webhook = settings.webhook;
  return {
    email: { enabled: settings.email.enabled, recipients: settings.email.recipients.join('\n') },
    smtp: {
      present: Boolean(smtp),
      host: smtp?.host ?? '',
      port: smtp?.port ? String(smtp.port) : '',
      tls: smtp?.tls === 'tls' ? 'tls' : 'starttls',
      username: smtp?.username ?? '',
      password: secret(smtp?.password),
      fromAddress: smtp?.fromAddress ?? '',
      fromName: smtp?.fromName ?? '',
    },
    ntfy: { enabled: settings.ntfy.enabled, server: settings.ntfy.server, topic: settings.ntfy.topic, token: secret(settings.ntfy.token) },
    webhook: { present: Boolean(webhook), enabled: webhook?.enabled ?? false, url: webhook?.url ?? '', secret: secret(webhook?.secret) },
    quiet: quietOf(settings),
    notifyResolved: settings.notifyResolved,
  };
}

/** One address per line, or separated by commas or spaces. */
export function parseRecipients(text: string): string[] {
  return text
    .split(/[\s,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/** The value to send for a secret: "" keeps, a new value replaces; never the mask. */
function sendSecret(field: SecretField): string {
  return field.clear || field.value === MASK ? '' : field.value;
}

export function toPayload(form: SettingsForm, original: NotificationSettings): NotificationSettings {
  const { smtpReady: _readOnly, ...rest } = original;
  void _readOnly;
  const payload: NotificationSettings = {
    ...rest,
    email: { ...original.email, enabled: form.email.enabled, recipients: parseRecipients(form.email.recipients), quiet: form.quiet },
    ntfy: { ...original.ntfy, enabled: form.ntfy.enabled, server: form.ntfy.server.trim(), topic: form.ntfy.topic.trim(), token: sendSecret(form.ntfy.token), clearToken: form.ntfy.token.clear, quiet: form.quiet },
    notifyResolved: form.notifyResolved,
  };
  if (original.webhook) {
    payload.webhook = { ...original.webhook, enabled: form.webhook.enabled, url: form.webhook.url.trim(), secret: sendSecret(form.webhook.secret), clearSecret: form.webhook.secret.clear, quiet: form.quiet };
  }
  if (original.smtp) {
    payload.smtp = {
      ...original.smtp,
      host: form.smtp.host.trim(),
      port: Number(form.smtp.port) || 0,
      tls: form.smtp.tls,
      username: form.smtp.username.trim(),
      password: sendSecret(form.smtp.password),
      clearPassword: form.smtp.password.clear,
      fromAddress: form.smtp.fromAddress.trim() || form.smtp.username.trim(),
      fromName: form.smtp.fromName.trim(),
    };
  }
  return payload;
}
