/**
 * @file ScheduleDialog.tsx
 * @description Edits a disk's self-test times: the weekly short test and the monthly long test, each on or off, with the day and the hour. Times are in the server's time zone.
 * Used by: the disk panel.
 */
import { useState } from 'react';
import { requestErrorMessage, saveSchedule, type Schedule } from '@/api';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { SelectField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { WEEKDAYS } from './diskText';

const HOURS = Array.from({ length: 24 }, (_, h) => h);
const DAYS = Array.from({ length: 28 }, (_, d) => d + 1);

function Check({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="flex items-center gap-2 text-[13.5px] font-medium text-[var(--ink)]">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="h-4 w-4 accent-[var(--coral-strong)]" />
      {label}
    </label>
  );
}

export function ScheduleDialog({ serial, schedule, onSaved, onClose }: { serial: string; schedule: Schedule; onSaved: (s: Schedule) => void; onClose: () => void }) {
  const [short, setShort] = useState(schedule.short);
  const [long, setLong] = useState(schedule.long);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      onSaved(await saveSchedule(serial, { short, long }));
      onClose();
    } catch (e) {
      setError(requestErrorMessage(e, 'Yard could not save the times.'));
      setBusy(false);
    }
  };

  return (
    <Dialog
      title="Self-test times"
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy} onClick={() => void save()}>
            Save
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-[13px] text-[var(--ink-2)]">Yard starts these tests inside the drive. A short test takes about two minutes, a long one hours; the disk stays usable. Times are the server’s local time.</p>
        <ErrorLine message={error} />
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">Short test</legend>
          <Check label="Short test, every week" checked={short.enabled} onChange={(enabled) => setShort({ ...short, enabled })} />
          <div className="grid grid-cols-2 gap-2.5">
            <SelectField label="Day" value={short.weekday} disabled={!short.enabled} onChange={(e) => setShort({ ...short, weekday: Number(e.target.value) })}>
              {WEEKDAYS.map((d, i) => (
                <option key={d} value={i}>
                  {d}
                </option>
              ))}
            </SelectField>
            <SelectField label="Hour" value={short.hour} disabled={!short.enabled} onChange={(e) => setShort({ ...short, hour: Number(e.target.value) })}>
              {HOURS.map((h) => (
                <option key={h} value={h}>
                  {String(h).padStart(2, '0')}:00
                </option>
              ))}
            </SelectField>
          </div>
        </fieldset>
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">Long test</legend>
          <Check label="Long test, every month" checked={long.enabled} onChange={(enabled) => setLong({ ...long, enabled })} />
          <div className="grid grid-cols-2 gap-2.5">
            <SelectField label="Day of the month" value={long.day} disabled={!long.enabled} onChange={(e) => setLong({ ...long, day: Number(e.target.value) })}>
              {DAYS.map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </SelectField>
            <SelectField label="Hour" value={long.hour} disabled={!long.enabled} onChange={(e) => setLong({ ...long, hour: Number(e.target.value) })}>
              {HOURS.map((h) => (
                <option key={h} value={h}>
                  {String(h).padStart(2, '0')}:00
                </option>
              ))}
            </SelectField>
          </div>
        </fieldset>
      </div>
    </Dialog>
  );
}
