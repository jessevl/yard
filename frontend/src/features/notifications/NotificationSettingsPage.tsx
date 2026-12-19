/**
 * @file NotificationSettingsPage.tsx
 * @description Where alerts go, Host › Notifications, from Frameer's settings kit: e-mail (on or off, the mail server it goes through and the recipients), ntfy (on or off; server, topic and token), a webhook (on or off; URL and signing secret), one quiet time for all of them (on or off, from and until, and whether failures come through), and whether resolutions are sent too. A switch or a time saves as it changes; the typed parts open in place and save with their own Save (parts.ts), and typed text not saved asks before the page is left. Secrets are never shown (settingsForm.ts). "Send a test" sends one message on each channel that is on, using what is typed in an open row even before it is saved, and shows each channel's answer. Sections the server does not send (an older server) are left out, and fields this build does not know are sent back unchanged.
 * Used by: the /host/notifications route.
 */
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { Group, Note, ROW_BUTTON, Row, SAVE_BUTTON, SwitchRow } from '@frameer/settings';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { getNotificationSettings, requestErrorMessage, saveNotificationSettings, testNotifications, type NotificationSettings, type QuietTime, type TestResults } from '@/api';
import { settingsPage } from '@/shell/settingsPages';
import { ErrorLine } from '@/ui/Page';
import { TimeRow } from '@/ui/settings/parts';
import { SettingsPage } from '@/ui/settings/SettingsPage';
import { useUnsavedText } from '@/ui/settings/unsaved';
import { Field, TextArea } from '@/ui/settings/Field';
import { SecretInput } from './fields';
import { MailServerSection } from './MailServerSection';
import { hostOf, mailServerWords, partChanged, recipientsWords, takePart, type Part } from './parts';
import { toForm, toPayload, type SettingsForm } from './settingsForm';

const CHANNEL_NAMES: Record<string, string> = { email: 'E-mail', ntfy: 'ntfy', webhook: 'Webhook' };
const EMAIL = /^[^\s@]+@[^\s@]+$/;

/** The one rule for the sender: empty is fine when the user name is an e-mail address, which is what mail goes from then. */
function senderMissing(smtp: SettingsForm['smtp']): string | null {
  if (!smtp.present || !smtp.host.trim() || smtp.fromAddress.trim() || EMAIL.test(smtp.username.trim())) return null;
  return 'Add the "Send from" address: your user name is not an e-mail address.';
}

function TestResultList({ results }: { results: TestResults }) {
  const entries = Object.entries(results);
  if (entries.length === 0) return <p className="text-[13px] text-[var(--ink-2)]">No channel is on, so nothing was sent.</p>;
  return (
    <ul aria-label="Test results" className="flex flex-col gap-1.5">
      {entries.map(([channel, result]) => (
        <li key={channel} className="flex flex-wrap items-center gap-2.5 text-[13px]">
          <StatusWord tone={result.ok ? 'ok' : 'bad'}>{result.ok ? 'Sent' : 'Failed'}</StatusWord>
          <span className="font-[550] text-[var(--ink)]">{CHANNEL_NAMES[channel] ?? channel}</span>
          {result.error ? <span className="min-w-0 flex-1 text-[var(--ink-2)]">{result.error}</span> : null}
        </li>
      ))}
    </ul>
  );
}

/** The inside of an opened typed part: its fields, Save, and the server's refusal under them. */
function PartForm({ children, onSave, changed, problem, busy }: { children: ReactNode; onSave: () => void; changed: boolean; problem: string | null; busy: boolean }) {
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (changed && !busy) onSave();
  };
  return (
    <form className="flex flex-col gap-3" onSubmit={submit}>
      {children}
      {problem ? (
        <p role="alert" className="text-[12.5px] text-[var(--hue-red-ink)]">
          {problem}
        </p>
      ) : null}
      <div className="flex justify-end">
        <button type="submit" className={SAVE_BUTTON} disabled={!changed || busy}>
          {busy ? 'Saving…' : 'Save'}
        </button>
      </div>
    </form>
  );
}

export function NotificationSettingsPage() {
  const [original, setOriginal] = useState<NotificationSettings | null>(null);
  const [draft, setDraft] = useState<SettingsForm | null>(null);
  const [open, setOpen] = useState<Part | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [partProblem, setPartProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [results, setResults] = useState<TestResults | null>(null);
  const [testError, setTestError] = useState<string | null>(null);
  const saved = original ? toForm(original) : null;
  useUnsavedText('notifications', Boolean(open && draft && saved && partChanged(open, draft, saved)));

  useEffect(() => {
    getNotificationSettings()
      .then((settings) => {
        setOriginal(settings);
        setDraft(toForm(settings));
      })
      .catch((reason: unknown) => setError(requestErrorMessage(reason, 'Yard could not read its notification settings.')));
  }, []);

  if (!original || !draft || !saved) {
    return (
      <SettingsPage page={settingsPage('notifications')} testId="notifications-page">
        <ErrorLine message={error} />
        {error ? null : <Note role="status">Reading the settings…</Note>}
      </SettingsPage>
    );
  }

  /** Saves `next` and takes what the server answers; the open part keeps its typed text. */
  const persist = async (next: SettingsForm, keepOpen: Part | null) => {
    const settings = await saveNotificationSettings(toPayload(next, original));
    const fresh = toForm(settings);
    setOriginal(settings);
    setDraft((current) => (keepOpen && current ? takePart(keepOpen, current, fresh) : fresh));
  };
  /** A switch or a time: saved as it changes. */
  const commit = (change: (form: SettingsForm) => SettingsForm) => {
    setError(null);
    persist(change(saved), open).catch((reason: unknown) => setError(requestErrorMessage(reason, 'Yard could not save the notification settings.')));
  };
  const savePart = async (part: Part) => {
    const next = takePart(part, draft, saved);
    const sender = part === 'smtp' && next.email.enabled ? senderMissing(next.smtp) : null;
    if (sender) return setPartProblem(sender);
    setSaving(true);
    setPartProblem(null);
    try {
      await persist(next, null);
      setOpen(null);
    } catch (reason) {
      setPartProblem(requestErrorMessage(reason, 'Yard could not save the notification settings.'));
    } finally {
      setSaving(false);
    }
  };
  /** Opening or closing a part starts it from what is saved. */
  const openPart = (part: Part) => (next: boolean) => {
    setDraft(takePart(part, saved, draft));
    setPartProblem(null);
    setOpen(next ? part : null);
  };
  const edit = (change: (form: SettingsForm) => SettingsForm) => setDraft((current) => (current ? change(current) : current));
  const test = async () => {
    setResults(null);
    const sender = senderMissing(draft.smtp);
    if (sender) return setTestError(sender);
    setTestError(null);
    setTesting(true);
    try {
      setResults(await testNotifications(toPayload(draft, original)));
    } catch (reason) {
      setTestError(requestErrorMessage(reason, 'Yard could not send the test.'));
    } finally {
      setTesting(false);
    }
  };
  const part = (p: Part) => ({ open: open === p, onOpenChange: openPart(p) });
  const form = (p: Part, fields: ReactNode) => (
    <PartForm onSave={() => void savePart(p)} changed={partChanged(p, draft, saved)} problem={partProblem} busy={saving}>
      {fields}
    </PartForm>
  );
  const quiet = (change: Partial<QuietTime>) => commit((f) => ({ ...f, quiet: { ...f.quiet, ...change } }));

  return (
    <SettingsPage page={settingsPage('notifications')} testId="notifications-page">
      <ErrorLine message={error} />
      <Group title="E-mail" foot={original.smtpReady === undefined ? undefined : original.smtpReady ? 'The mail server is set up; Yard’s own e-mail uses it too.' : 'E-mail needs a mail server.'} testId="notify-email">
        <SwitchRow line="mail" label="Send alerts by e-mail" on={saved.email.enabled} onChange={(enabled) => commit((f) => ({ ...f, email: { ...f.email, enabled } }))} testId="row-email" />
        {saved.smtp.present ? (
          <Row line="server" label="Mail server" hint={saved.smtp.username || undefined} value={mailServerWords(saved.smtp)} {...part('smtp')} testId="row-mail-server">
            {form('smtp', <MailServerSection smtp={draft.smtp} fromError={partProblem && senderMissing(draft.smtp) ? partProblem : null} onChange={(change) => edit((f) => ({ ...f, smtp: change(f.smtp) }))} />)}
          </Row>
        ) : null}
        <Row line="people" label="Recipients" hint={saved.email.recipients.split(/\s+/)[0] || undefined} value={recipientsWords(saved.email.recipients)} {...part('recipients')} testId="row-recipients">
          {form('recipients', <TextArea label="Who gets the e-mails" help="One address per line, up to 20." placeholder={'anna@example.com\nmark@example.com'} value={draft.email.recipients} onChange={(recipients) => edit((f) => ({ ...f, email: { ...f.email, recipients } }))} />)}
        </Row>
      </Group>

      <Group title="ntfy" foot="Push to a phone with the ntfy app." testId="notify-ntfy">
        <SwitchRow line="smartphone" label="Send alerts to ntfy" on={saved.ntfy.enabled} onChange={(enabled) => commit((f) => ({ ...f, ntfy: { ...f.ntfy, enabled } }))} testId="row-ntfy" />
        <Row line="send" label="Server and topic" hint={saved.ntfy.server || undefined} value={saved.ntfy.topic || 'Not set'} {...part('ntfy')} testId="row-ntfy-topic">
          {form(
            'ntfy',
            <>
              <Field label="Server" placeholder="https://ntfy.sh" value={draft.ntfy.server} onChange={(server) => edit((f) => ({ ...f, ntfy: { ...f.ntfy, server } }))} />
              <Field label="Topic" help="On a public server, the topic is as good as a password: pick one nobody guesses." value={draft.ntfy.topic} onChange={(topic) => edit((f) => ({ ...f, ntfy: { ...f.ntfy, topic } }))} />
              <SecretInput label="Access token" field={draft.ntfy.token} onChange={(token) => edit((f) => ({ ...f, ntfy: { ...f.ntfy, token } }))} />
            </>,
          )}
        </Row>
      </Group>

      {saved.webhook.present ? (
        <Group title="Webhook" foot="A signed JSON POST for each alert." testId="notify-webhook">
          <SwitchRow line="link" label="Send alerts to a webhook" on={saved.webhook.enabled} onChange={(enabled) => commit((f) => ({ ...f, webhook: { ...f.webhook, enabled } }))} testId="row-webhook" />
          <Row line="globe" label="Address" value={saved.webhook.url ? hostOf(saved.webhook.url) : 'Not set'} {...part('webhook')} testId="row-webhook-url">
            {form(
              'webhook',
              <>
                <Field label="URL" type="url" placeholder="https://hooks.example.com/yard" value={draft.webhook.url} onChange={(url) => edit((f) => ({ ...f, webhook: { ...f.webhook, url } }))} />
                <SecretInput label="Signing secret" field={draft.webhook.secret} onChange={(secret) => edit((f) => ({ ...f, webhook: { ...f.webhook, secret } }))} />
              </>,
            )}
          </Row>
        </Group>
      ) : null}

      <Group title="Quiet time" foot="One setting for every channel, in the server’s time zone." testId="notify-quiet">
        <SwitchRow line="moon" label="Quiet time" hint="Messages wait until it ends." on={saved.quiet.enabled} onChange={(enabled) => quiet({ enabled })} testId="row-quiet" />
        {saved.quiet.enabled ? (
          <>
            <TimeRow line="timer" label="From" value={saved.quiet.start} onChange={(start) => quiet({ start })} testId="row-quiet-from" />
            <TimeRow line="timer" label="Until" value={saved.quiet.end} onChange={(end) => quiet({ end })} testId="row-quiet-until" />
            <SwitchRow line="alert" label="Let failures through" hint="A failed alert is sent at once, even in quiet time." on={saved.quiet.urgent} onChange={(urgent) => quiet({ urgent })} testId="row-quiet-urgent" />
          </>
        ) : null}
      </Group>

      <Group title="When alerts clear">
        <SwitchRow line="check" label="Notify when an alert resolves" hint="A short “Resolved” message on each channel." on={saved.notifyResolved} onChange={(notifyResolved) => commit((f) => ({ ...f, notifyResolved }))} testId="row-resolved" />
      </Group>

      <Group title="Try it" foot="Uses what is typed in an open row, even before you save. Sends on every channel that is on." testId="notify-test">
        <Row
          line="send"
          label="Send a test"
          control={
            <button type="button" className={ROW_BUTTON} disabled={testing} onClick={() => void test()}>
              {testing ? 'Sending…' : 'Send a test'}
            </button>
          }
        />
      </Group>
      <div role="status" aria-live="polite" className="-mt-3 px-1">
        {results ? <TestResultList results={results} /> : null}
        {testError ? <p className="text-[13px] text-[var(--hue-red-ink)]">{testError}</p> : null}
      </div>
    </SettingsPage>
  );
}
