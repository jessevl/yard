/**
 * @file settingsForm.test.ts
 * @description Secrets in the notification settings: never shown, kept when the field is left empty, replaced when typed, removed with the clear flag; fields this build does not know go back unchanged and the read-only `smtpReady` is left out.
 */
import { describe, expect, it } from 'vitest';
import type { NotificationSettings } from '@/api';
import { MASK, parseRecipients, toForm, toPayload } from './settingsForm';

const quiet = { enabled: false, start: '22:00', end: '07:00', urgent: false };

const stored: NotificationSettings = {
  email: { enabled: true, recipients: ['jelle@example.com', 'ops@example.com'], quiet: { ...quiet, enabled: true } },
  ntfy: { enabled: true, server: 'https://ntfy.sh', topic: 'orchard-alerts', token: MASK, clearToken: false, quiet },
  webhook: { enabled: false, url: 'https://hooks.example.com/yard', secret: MASK, clearSecret: false, quiet },
  smtp: { host: 'smtp.example.com', port: 587, tls: 'starttls', username: 'yard@example.com', password: MASK, clearPassword: false, fromAddress: 'yard@example.com', fromName: 'Yard' },
  notifyResolved: true,
  smtpReady: true,
  futureChannel: { enabled: false },
};

describe('notification settings form', () => {
  it('never puts a stored secret in the form', () => {
    const form = toForm(stored);
    expect(form.ntfy.token).toEqual({ value: '', stored: true, clear: false });
    expect(form.smtp.password.value).toBe('');
    expect(form.webhook.secret.stored).toBe(true);
    expect(toForm({ ...stored, ntfy: { ...stored.ntfy, token: '' } }).ntfy.token.stored).toBe(false);
  });

  it('keeps every stored secret when the fields are left empty', () => {
    const payload = toPayload(toForm(stored), stored);
    expect(payload.ntfy.token).toBe('');
    expect(payload.ntfy.clearToken).toBe(false);
    expect(payload.smtp?.password).toBe('');
    expect(payload.smtp?.clearPassword).toBe(false);
    expect(payload.webhook?.secret).toBe('');
    expect(JSON.stringify(payload)).not.toContain(MASK);
  });

  it('sends a typed secret, and the clear flag on Remove', () => {
    const form = toForm(stored);
    form.ntfy.token = { ...form.ntfy.token, value: 'tk_new' };
    form.smtp.password = { ...form.smtp.password, value: 'old', clear: true };
    const payload = toPayload(form, stored);
    expect(payload.ntfy.token).toBe('tk_new');
    expect(payload.smtp?.password).toBe('');
    expect(payload.smtp?.clearPassword).toBe(true);
  });

  it('keeps unknown fields, drops smtpReady and leaves out sections the server did not send', () => {
    const payload = toPayload(toForm(stored), stored);
    expect(payload.futureChannel).toEqual({ enabled: false });
    expect('smtpReady' in payload).toBe(false);
    const { smtp: _s, webhook: _w, ...older } = stored;
    void _s;
    void _w;
    const plain = toPayload(toForm(older), older);
    expect('smtp' in plain).toBe(false);
    expect('webhook' in plain).toBe(false);
  });

  it('reads recipients one per line or separated by commas', () => {
    expect(parseRecipients('a@x.org\nb@x.org, c@x.org;  \n')).toEqual(['a@x.org', 'b@x.org', 'c@x.org']);
    expect(toPayload(toForm(stored), stored).email.recipients).toEqual(['jelle@example.com', 'ops@example.com']);
  });
});
