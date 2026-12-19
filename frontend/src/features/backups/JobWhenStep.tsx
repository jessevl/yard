/**
 * @file JobWhenStep.tsx
 * @description The When step of New backup: every day, every week or a custom cron line, the time, whether it runs on schedule, how many restore points to keep, and Facts for what is kept, the first run (its size, when the storage map knows it) and what the runs after it copy.
 * Used by: JobEditor.
 */
import { formatBytes } from '@/lib/format';
import { Segmented } from '@/ui/controls';
import { SelectField, TextField } from '@/ui/fields';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import type { JobDraft } from './jobForm';

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

interface Props {
  draft: JobDraft;
  system: boolean;
  /** The total size of what is chosen, when known. */
  total: number | null;
  /** The names of the chosen destinations. */
  placeNames: readonly string[];
  set: <K extends keyof JobDraft>(key: K, value: JobDraft[K]) => void;
  onRetention: (key: 'daily' | 'weekly' | 'monthly', value: string) => void;
}

export function JobWhenStep({ draft, system, total, placeNames, set, onRetention }: Props) {
  const { daily, weekly, monthly } = draft.retention;
  const keeps = [daily, weekly, monthly].some(Number.isNaN) ? '' : `${daily} daily · ${weekly} weekly · ${monthly} monthly`;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          label="Schedule"
          options={[
            { value: 'daily', label: 'Every day' },
            { value: 'weekly', label: 'Every week' },
            { value: 'custom', label: 'Custom' },
          ]}
          value={draft.kind}
          onChange={(kind) => set('kind', kind)}
        />
      </div>
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(160px,1fr))]">
        {draft.kind === 'weekly' ? (
          <SelectField label="Day" value={String(draft.weekday)} onChange={(e) => set('weekday', Number(e.target.value))}>
            {DAYS.map((day, i) => (
              <option key={day} value={i}>
                {day}
              </option>
            ))}
          </SelectField>
        ) : null}
        {draft.kind === 'custom' ? (
          <TextField
            label="Schedule (five fields)"
            value={draft.cron}
            onChange={(e) => set('cron', e.target.value)}
            spellCheck={false}
            help="Minute, hour, day, month, weekday. Every day at 02:00 is 0 2 * * *."
          />
        ) : (
          <TextField label="Time" type="time" value={draft.time} onChange={(e) => set('time', e.target.value)} />
        )}
      </div>
      {!system ? (
        <label htmlFor="enabled" className="flex min-h-8 items-center gap-2 text-[13.5px] text-[var(--ink)]">
          <input id="enabled" type="checkbox" checked={draft.enabled} onChange={(e) => set('enabled', e.target.checked)} className="h-4 w-4 accent-[var(--coral-strong)]" />
          Run on this schedule
        </label>
      ) : null}
      <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(110px,1fr))]">
        {(['daily', 'weekly', 'monthly'] as const).map((key) => (
          <TextField key={key} label={`Keep ${key}`} type="number" min={0} value={Number.isNaN(draft.retention[key]) ? '' : draft.retention[key]} onChange={(e) => onRetention(key, e.target.value)} />
        ))}
      </div>
      <Facts>
        {keeps ? <Fact label="Keeps">{keeps}</Fact> : null}
        {total !== null && placeNames.length > 0 ? <Fact label="First run">{`Copies ${formatBytes(total)} to ${placeNames.join(' and ')}`}</Fact> : null}
        <Fact label="After that">Only what changed</Fact>
      </Facts>
    </div>
  );
}
