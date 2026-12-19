/**
 * @file InstallDialog.tsx
 * @description "Install N updates" as three steps: When (now, with the log to watch, or once at a time, which Yard sets as the one-off install), Restart (the "restart on its own" setting as a switch; off means Host says Restart needed until a person restarts and types restart) and Come back (what happens after). The switch saves as it is flipped, as it does in the Install plan panel. Install either starts the job, which the page then follows in its log dialog, or sets the one-off time.
 * Used by: the Host updates page.
 */
import { useState, type ReactNode } from 'react';
import type { HostUpdates } from '@/api';
import { formatDateTime } from '@/lib/format';
import { Step, Steps } from '@frameer/components/ui/Steps';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { SwitchRow } from './fields';
import { nextOccurrence } from './hostUpdatesText';

type When = 'now' | 'once';

function Choice({ checked, onSelect, title, line, children }: { checked: boolean; onSelect: () => void; title: string; line: string; children?: ReactNode }) {
  return (
    <div className={`flex flex-col gap-2 rounded-[14px] border px-3 py-2.5 text-[13.5px] ${checked ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)]'}`}>
      <label className="flex cursor-pointer items-center gap-2.5">
        <input type="radio" name="install-when" checked={checked} onChange={onSelect} className="accent-[var(--coral-strong)]" />
        <span className="min-w-0 flex-1">
          <b className="font-semibold text-[var(--ink)]">{title}</b>
          <span className="block text-xs text-[var(--ink-2)]">{line}</span>
        </span>
      </label>
      {children}
    </div>
  );
}

export function InstallDialog({ data, onClose }: { data: HostUpdates; onClose: () => void }) {
  const { counts, restart, settings } = data;
  const store = useHostUpdatesStore.getState();
  const [when, setWhen] = useState<When>('now');
  const [time, setTime] = useState(settings.schedule.time || '03:30');
  const [busy, setBusy] = useState(false);
  const validTime = /^\d{2}:\d{2}$/.test(time);

  const install = async () => {
    setBusy(true);
    if (when === 'now') await store.start('install');
    else await store.schedule(nextOccurrence(time));
    setBusy(false);
    onClose();
  };

  return (
    <Dialog
      title={`Install ${counts.total} ${counts.total === 1 ? 'update' : 'updates'}`}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy || (when === 'once' && !validTime)} data-autofocus onClick={() => void install()}>
            {when === 'once' ? 'Set the time' : 'Install'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pb-2 pt-1 text-[13.5px] text-[var(--ink)]" data-testid="install-dialog">
        <p className="text-[12.5px] text-[var(--ink-2)]">
          {counts.security} security · {counts.regular} regular
        </p>
        <Steps label="Install in three steps">
          <Step state="current" title="When">
            <div role="radiogroup" aria-label="When to install" className="flex flex-col gap-1.5">
              <Choice checked={when === 'now'} onSelect={() => setWhen('now')} title="Now" line="Your apps keep running while the updates install; you can watch the log." />
              <Choice checked={when === 'once'} onSelect={() => setWhen('once')} title="Once, at a time" line={settings.schedule.at ? `Already set for ${formatDateTime(settings.schedule.at)}; this replaces it. The nightly schedule stays as it is.` : 'The nightly schedule stays as it is. A scheduled install waits for a running backup to finish.'}>
                {when === 'once' ? <TextField label="At (next time the clock shows)" type="time" value={time} onChange={(event) => setTime(event.target.value)} /> : null}
              </Choice>
            </div>
          </Step>
          <Step state="todo" title="Restart">
            <span className="text-[12.5px] text-[var(--ink-2)]">
              {restart.required ? 'These updates need a restart. Shares and apps are unreachable for a few minutes.' : 'None of the waiting updates needs a restart now. A later one might.'}
            </span>
            <div className="rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper-2)] px-3.5">
              <SwitchRow label="Restart on its own when an update needs it" checked={settings.autoRestart} onChange={(autoRestart) => void store.saveSettings({ autoRestart })} />
            </div>
            <span className="text-[12.5px] text-[var(--ink-2)]">Off: Host says “Restart needed” until you restart and type restart to confirm. On: Yard restarts only within 3 hours after the install time and never while a backup runs.</span>
          </Step>
          <Step state="todo" title="Come back">
            <span className="text-[12.5px] text-[var(--ink-2)]">Apps that were running start again by themselves, in order, once the server is back. This page reconnects by itself.</span>
          </Step>
        </Steps>
      </div>
    </Dialog>
  );
}
