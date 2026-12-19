/**
 * @file RulePanel.tsx
 * @description One alert rule in the side panel: switch it on or off, change its thresholds and how long the condition must hold before the alert opens. The numbers are checked here against the same ranges the backend enforces, and the backend's refusal shows as it is.
 * Used by: the Alerts page, through the shell's side panel slot.
 */
import { useState } from 'react';
import type { AlertRule } from '@/api';
import { useAlertsStore } from '@/stores/alertsStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { PanelNote, PanelSection } from '@/ui/Property';
import { ruleName, thresholdInfo, validateRule } from './alertText';

export function RulePanel({ rule }: { rule: AlertRule }) {
  const saveRule = useAlertsStore((s) => s.saveRule);
  const [enabled, setEnabled] = useState(rule.enabled);
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(Object.entries(rule.thresholds).map(([k, v]) => [k, String(v)])));
  const [minutes, setMinutes] = useState(String(Math.round(rule.forSeconds / 60)));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const names = Object.keys(rule.thresholds);

  const submit = async () => {
    const thresholds = Object.fromEntries(names.map((name) => [name, Number(values[name])]));
    const problem = validateRule(thresholds, Number(minutes));
    setError(problem);
    setSaved(false);
    if (problem) return;
    setBusy(true);
    const ok = await saveRule({ key: rule.key, enabled, thresholds, forSeconds: Math.round(Number(minutes) * 60) });
    setBusy(false);
    setSaved(ok);
  };

  return (
    <form
      className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]"
      data-testid="rule-panel"
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}
    >
      <p className="text-[14px] font-[550] text-[var(--ink)]">{ruleName(rule.key)}</p>
      <label className="flex items-center gap-2 text-[13px] text-[var(--ink)]">
        <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
        This rule is on
      </label>
      <PanelSection title="When it opens">
        {names.map((name) => (
          <TextField
            key={name}
            label={thresholdInfo(name).label}
            help={thresholdInfo(name).help || undefined}
            type="number"
            inputMode="decimal"
            value={values[name] ?? ''}
            onChange={(e) => setValues({ ...values, [name]: e.target.value })}
          />
        ))}
        <TextField label="Condition holds for (minutes)" help="0 opens the alert at once." type="number" inputMode="numeric" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
      </PanelSection>
      {error ? (
        <p role="alert" className="text-[12.5px] font-medium" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}
      {saved ? <p role="status" className="text-[12.5px] text-[var(--ink-2)]">Saved. Yard checks again now.</p> : null}
      <button type="submit" className={`${CORAL_BUTTON} self-start`} disabled={busy}>
        {busy ? 'Saving…' : 'Save rule'}
      </button>
      <PanelNote>A rule that is off opens no new alerts. Alerts already open stay until they clear.</PanelNote>
    </form>
  );
}
