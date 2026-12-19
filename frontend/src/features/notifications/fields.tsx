/**
 * @file fields.tsx
 * @description The secret field inside the notification settings' opened rows, drawn with Frameer's settings kit's field (`FIELD`) and its small label: it never shows the stored value (empty keeps it, Remove clears it at the next save). The plain fields are the settings pages' own (ui/settings/Field).
 * Used by: NotificationSettingsPage and MailServerSection.
 */
import { useId } from 'react';
import { FIELD, ROW_BUTTON } from '@frameer/settings';
import type { SecretField } from './settingsForm';

const LABEL = 'text-[12.5px] font-medium text-[var(--ink-2)]';
const HELP = 'text-[12px] text-[var(--ink-2)]';

/** A secret: the stored value is never shown; the field says one is saved, empty keeps it, Remove clears it. */
export function SecretInput({ label, field, onChange, className = '' }: { label: string; field: SecretField; onChange: (field: SecretField) => void; className?: string }) {
  const id = useId();
  const help = field.clear ? 'Will be removed when you save.' : field.stored ? 'Saved. Leave empty to keep it, or type a new one.' : 'None saved.';
  return (
    <div className={`flex min-w-0 flex-col gap-1.5 ${className}`}>
      <label htmlFor={id} className={LABEL}>
        {label}
      </label>
      <div className="flex items-center gap-2">
        <input
          id={id}
          type="password"
          autoComplete="new-password"
          value={field.value}
          disabled={field.clear}
          placeholder={field.stored && !field.clear ? '••••••••' : ''}
          onChange={(event) => onChange({ ...field, value: event.target.value })}
          aria-describedby={`${id}-help`}
          className={FIELD}
        />
        {field.stored ? (
          <button type="button" className={ROW_BUTTON} aria-pressed={field.clear} aria-label={field.clear ? `Keep the ${label.toLowerCase()}` : `Remove the ${label.toLowerCase()}`} onClick={() => onChange({ ...field, value: '', clear: !field.clear })}>
            {field.clear ? 'Keep' : 'Remove'}
          </button>
        ) : null}
      </div>
      <p id={`${id}-help`} className={HELP}>
        {help}
      </p>
    </div>
  );
}
