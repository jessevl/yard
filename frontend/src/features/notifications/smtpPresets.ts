/**
 * @file smtpPresets.ts
 * @description The mail providers people use, with the server, port and encryption each one needs, so a person picks a name instead of typing three technical settings. "Another server" keeps the three fields for anyone else.
 * Used by: MailServerSection.
 */

export type PresetId = 'gmail' | 'outlook' | 'fastmail' | 'icloud' | 'custom';

export interface SmtpPreset {
  id: PresetId;
  label: string;
  host: string;
  port: number;
  tls: 'starttls' | 'tls';
  /** What a person has to know to sign in with this provider. */
  help: string;
}

export const SMTP_PRESETS: readonly SmtpPreset[] = [
  { id: 'gmail', label: 'Gmail', host: 'smtp.gmail.com', port: 587, tls: 'starttls', help: 'Use an app password: Google does not accept your normal password here. Make one under Google Account, Security, App passwords.' },
  { id: 'outlook', label: 'Outlook or Microsoft 365', host: 'smtp.office365.com', port: 587, tls: 'starttls', help: 'Use your full address as the user name. If sign-in fails, ask your administrator to allow SMTP for this mailbox.' },
  { id: 'fastmail', label: 'Fastmail', host: 'smtp.fastmail.com', port: 465, tls: 'tls', help: 'Use an app password made under Settings, Privacy and security, Integrations.' },
  { id: 'icloud', label: 'iCloud Mail', host: 'smtp.mail.me.com', port: 587, tls: 'starttls', help: 'Use an app-specific password made at account.apple.com, and your full iCloud address as the user name.' },
  { id: 'custom', label: 'Another server', host: '', port: 587, tls: 'starttls', help: 'Ask your mail provider for the server name, port and encryption.' },
];

/** The preset a saved server matches; "custom" for any other host, null when none is set. */
export function presetOf(host: string): PresetId | null {
  if (!host) return null;
  return SMTP_PRESETS.find((p) => p.id !== 'custom' && p.host === host.toLowerCase())?.id ?? 'custom';
}

export function presetById(id: PresetId): SmtpPreset {
  return SMTP_PRESETS.find((p) => p.id === id) ?? (SMTP_PRESETS[SMTP_PRESETS.length - 1] as SmtpPreset);
}
