/**
 * @file parts.ts
 * @description The typed parts of the notification settings that open in place and save on their own (the mail server, the recipients, ntfy's server, topic and token, the webhook's address and secret): how each is taken from one form into another, whether it changed, and what its row says while closed. Pure. A switch or a time saves on its own outside these parts; "Send a test" sends the saved settings with the open part's typed text.
 * Used by: NotificationSettingsPage.
 */
import { parseRecipients, type SettingsForm } from './settingsForm';
import { presetById, presetOf } from './smtpPresets';

export type Part = 'smtp' | 'recipients' | 'ntfy' | 'webhook';

/** `into` with `from`'s typed text for the part. */
export function takePart(part: Part, from: SettingsForm, into: SettingsForm): SettingsForm {
  switch (part) {
    case 'smtp':
      return { ...into, smtp: from.smtp };
    case 'recipients':
      return { ...into, email: { ...into.email, recipients: from.email.recipients } };
    case 'ntfy':
      return { ...into, ntfy: { ...into.ntfy, server: from.ntfy.server, topic: from.ntfy.topic, token: from.ntfy.token } };
    case 'webhook':
      return { ...into, webhook: { ...into.webhook, url: from.webhook.url, secret: from.webhook.secret } };
  }
}

/** Whether the part's typed text differs between the two forms. */
export function partChanged(part: Part, a: SettingsForm, b: SettingsForm): boolean {
  return JSON.stringify(takePart(part, a, b)) !== JSON.stringify(b);
}

/** The closed mail server row's value: the provider's name, the host for another server, or that none is set. */
export function mailServerWords(smtp: SettingsForm['smtp']): string {
  const preset = presetOf(smtp.host);
  if (!preset) return 'Not set up';
  return preset === 'custom' ? smtp.host : presetById(preset).label;
}

export function recipientsWords(text: string): string {
  const n = parseRecipients(text).length;
  return n === 0 ? 'None' : `${n} ${n === 1 ? 'address' : 'addresses'}`;
}

/** The host of a URL, for a closed row; the text itself when it is not one. */
export function hostOf(url: string): string {
  try {
    return new URL(url).host || url;
  } catch {
    return url;
  }
}
