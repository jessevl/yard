/**
 * @file InstallPlanPanel.tsx
 * @description The side panel, "Install plan": when updates install (now, once at the next time the clock shows a chosen HH:MM, or every night) and whether the server restarts by itself after an install that needs it (off by default). Choosing a schedule saves it at once.
 * Used by: the Host updates page, through the shell's side panel.
 */
import { useState } from 'react';
import type { HostUpdateSettings } from '@/api';
import { formatDateTime } from '@/lib/format';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { Kicker } from '@/ui/Card';
import { PanelNote } from '@/ui/Property';
import { TextField } from '@/ui/fields';
import { SwitchRow } from './fields';
import { nextOccurrence, whenOf, type InstallWhen } from './hostUpdatesText';

const CHOICES: { id: InstallWhen; label: string }[] = [
  { id: 'now', label: 'Now, when I choose Install' },
  { id: 'once', label: 'Once, at a time' },
  { id: 'nightly', label: 'Every night' },
];

export function InstallPlanPanel({ settings }: { settings: HostUpdateSettings }) {
  const store = useHostUpdatesStore.getState();
  const when = whenOf(settings);
  const [time, setTime] = useState(settings.schedule.time || '03:30');

  const choose = (next: InstallWhen) => {
    if (next === 'now') {
      if (settings.schedule.at) void store.schedule(null);
      if (settings.schedule.mode !== 'off') void store.saveSettings({ schedule: { mode: 'off' } });
    } else if (next === 'once') {
      void store.saveSettings({ schedule: { mode: 'off' } }).then(() => store.schedule(nextOccurrence(time)));
    } else {
      if (settings.schedule.at) void store.schedule(null);
      void store.saveSettings({ schedule: { mode: 'nightly', time } });
    }
  };

  const changeTime = (value: string) => {
    setTime(value);
    if (!/^\d{2}:\d{2}$/.test(value)) return;
    if (when === 'nightly') void store.saveSettings({ schedule: { time: value } });
    if (when === 'once') void store.schedule(nextOccurrence(value));
  };

  return (
    <div className="flex flex-col gap-4" data-testid="install-plan">
      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5">
          <Kicker>When</Kicker>
        </legend>
        {CHOICES.map((choice) => (
          <label key={choice.id} className={`flex cursor-pointer items-center gap-2.5 rounded-[13px] border px-3 py-2 text-[13.5px] ${when === choice.id ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)]'}`}>
            <input type="radio" name="install-when" checked={when === choice.id} onChange={() => choose(choice.id)} />
            <span className="text-[var(--ink)]">{choice.label}</span>
          </label>
        ))}
        {when !== 'now' ? <TextField label={when === 'once' ? 'At (next time it is…)' : 'Every night at'} type="time" value={time} onChange={(e) => changeTime(e.target.value)} /> : null}
        {when === 'once' && settings.schedule.at ? <PanelNote>Installs once on {formatDateTime(settings.schedule.at)}.</PanelNote> : null}
        {when !== 'now' ? <PanelNote>A scheduled install waits for a running backup to finish first.</PanelNote> : null}
      </fieldset>
      <section className="flex flex-col gap-1" aria-label="Restart">
        <Kicker>Restart</Kicker>
        <SwitchRow label="Restart on its own when an update needs it" checked={settings.autoRestart} onChange={(autoRestart) => void store.saveSettings({ autoRestart })} />
        <PanelNote>Off by default. With it off, Yard asks you first and shows the restart on this page until it is done. With it on, Yard restarts only within 3 hours after the install time and never while a backup runs.</PanelNote>
      </section>
    </div>
  );
}
