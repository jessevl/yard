/**
 * @file parts.tsx
 * @description Yard's few settings rows that are compositions of Frameer's settings kit, for kinds of setting the kit has no row for: a time of day (`TimeRow`, Frameer's TimeField on a kit row), a few days of the week (`DaysRow`, pressed pills on a kit row, under the name on a phone), and the inside of a danger row that asks for a word typed in full (`TypedConfirm`, the kit's DangerConfirm with its field and the server's refusal under it).
 * Used by: Power, Notifications (quiet time) and the other settings pages.
 */
import { useId, useState, type ReactNode } from 'react';
import { DangerConfirm, FIELD, ROW_BUTTON, Row } from '@frameer/settings';
import { TimeField } from '@frameer/components/ui/date/TimeField';
import type { LineName } from '@/icons/LineIcon';

/** A time of day that saves when it settles (on blur, Enter or a step picked). */
export function TimeRow({ line, label, hint, value, onChange, disabled, testId }: { line?: LineName; label: string; hint?: ReactNode; value: string; onChange: (time: string) => void; disabled?: boolean; testId?: string }) {
  return (
    <Row
      line={line}
      label={label}
      hint={hint}
      testId={testId}
      control={
        <span className="w-[112px] flex-none">
          <TimeField label={label} hideLabel value={value} step={15} disabled={disabled} onChange={(time) => time && time !== value && onChange(time)} />
        </span>
      }
    />
  );
}

const DAY_NAMES = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const PRESSED = 'aria-pressed:bg-[var(--coral-soft)] aria-pressed:text-[var(--coral-ink)] aria-pressed:shadow-[inset_0_0_0_1px_var(--coral-line)]';

/** Days of the week, each a pressed pill (Monday first); saves as one is pressed. Empty means every day, which the hint says. */
export function DaysRow({ line, label, hint, days, onChange, disabled, testId }: { line?: LineName; label: string; hint?: ReactNode; days: readonly number[]; onChange: (days: number[]) => void; disabled?: boolean; testId?: string }) {
  const toggle = (day: number) => onChange(days.includes(day) ? days.filter((d) => d !== day) : [...days, day].sort((a, b) => a - b));
  return (
    <Row
      line={line}
      label={label}
      hint={hint}
      testId={testId}
      stack
      control={
        <span role="group" aria-label={label} className="flex flex-wrap gap-1.5">
          {[1, 2, 3, 4, 5, 6, 0].map((day) => (
            <button key={day} type="button" aria-pressed={days.includes(day)} disabled={disabled} onClick={() => toggle(day)} className={`${ROW_BUTTON} min-w-[44px] px-2.5 ${PRESSED}`}>
              {DAY_NAMES[day]}
            </button>
          ))}
        </span>
      }
    />
  );
}

/**
 * The inside of a danger row that asks for a word (the server's name) typed in full before the red-ink button acts.
 * `onConfirm` gets what was typed and answers the server's refusal in words, or null when it went ahead.
 */
export function TypedConfirm({ consequence, word, ignoreCase = false, confirmLabel, busyLabel, onConfirm, after, testId }: { consequence: ReactNode; word: string; ignoreCase?: boolean; confirmLabel: string; busyLabel?: string; onConfirm: (typed: string) => Promise<string | null>; after?: ReactNode; testId?: string }) {
  const id = useId();
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const given = ignoreCase ? typed.trim().toLowerCase() : typed.trim();
  const ready = word !== '' && given === (ignoreCase ? word.toLowerCase() : word);
  const go = async () => {
    setBusy(true);
    setProblem(null);
    const refused = await onConfirm(typed.trim());
    setBusy(false);
    if (refused) setProblem(refused);
    else setTyped('');
  };
  return (
    <DangerConfirm consequence={consequence} confirmLabel={confirmLabel} busyLabel={busyLabel} busy={busy} disabled={!ready} onConfirm={() => void go()} testId={testId} after={after}>
      <label htmlFor={id} className="block text-[12.5px] font-medium text-[var(--ink-2)]">
        Type <b className="font-mono font-semibold text-[var(--ink)]">{word}</b> to confirm
      </label>
      <input id={id} value={typed} autoComplete="off" autoCapitalize="none" spellCheck={false} aria-invalid={problem ? true : undefined} onChange={(event) => setTyped(event.target.value)} className={FIELD} />
      {problem ? (
        <p role="alert" className="text-[12.5px] text-[var(--hue-red-ink)]">
          {problem}
        </p>
      ) : null}
    </DangerConfirm>
  );
}
