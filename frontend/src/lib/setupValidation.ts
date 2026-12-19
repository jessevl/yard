/**
 * @file setupValidation.ts
 * @description The checks the setup form makes before it asks the server, mirroring backend/internal/auth/service.go so most mistakes are caught while typing: the name becomes the Linux user (lowercase, a letter first, at most 32 characters, not a system account), the password has at least 10 characters and is typed twice, the code has 6 digits. The server checks everything again; its answer is shown as it comes.
 * Used by: the setup and sign-in screens.
 */

export const MIN_PASSWORD = 10;

/** What `useradd` accepts on Debian and Ubuntu without --badname (the server's linuxNamePattern). */
const LINUX_NAME = /^[a-z_][a-z0-9_-]{0,31}$/;

/** System accounts a person must never become (a subset of the server's list; the server has the rest). */
const RESERVED = new Set(['root', 'daemon', 'bin', 'sys', 'sync', 'games', 'man', 'lp', 'mail', 'news', 'uucp', 'proxy', 'www-data', 'backup', 'list', 'irc', 'nobody', 'sshd', 'ubuntu', 'admin', 'sudo', 'docker', 'yard']);

export interface AccountInput {
  name: string;
  email: string;
  password: string;
  confirm: string;
  code: string;
}

export type AccountErrors = Partial<Record<keyof AccountInput, string>>;

/** The name as it will be stored: Linux user names are lowercase, so typing capitals still gives the right name. */
export function normalizeName(raw: string): string {
  return raw.trim().toLowerCase();
}

/** Keeps only digits, at most six: authenticators show "123 456", people paste it with the space. */
export function normalizeCode(raw: string): string {
  return raw.replace(/\D/g, '').slice(0, 6);
}

export function nameError(name: string): string | undefined {
  if (!name) return 'Enter a name.';
  if (!LINUX_NAME.test(name)) return 'Use lowercase letters, digits, - and _, starting with a letter.';
  if (RESERVED.has(name) || name.startsWith('systemd-')) return 'That name belongs to the system. Pick another.';
  return undefined;
}

export function codeError(code: string): string | undefined {
  return /^\d{6}$/.test(code) ? undefined : 'Enter the 6-digit code from your authenticator app.';
}

/** Every problem with the account form, by field; empty when it can be sent. */
export function validateAccount(input: AccountInput): AccountErrors {
  const errors: AccountErrors = {};
  const name = nameError(input.name);
  if (name) errors.name = name;
  if (!/^[^\s@<>,;"]+@[^\s@<>,;"]+\.[^\s@<>,;"]+$/.test(input.email.trim())) errors.email = 'Enter an e-mail address like anna@example.com.';
  if (input.password.length < MIN_PASSWORD) errors.password = `Use at least ${MIN_PASSWORD} characters.`;
  if (input.confirm !== input.password) errors.confirm = 'The two passwords are not the same.';
  const code = codeError(input.code);
  if (code) errors.code = code;
  return errors;
}

export { groupSecret } from '@/lib/totp';
