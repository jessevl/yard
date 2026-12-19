/**
 * @file AuthFields.tsx
 * @description The form parts the signed-out and setup screens share: a labelled field with its help and error tied to the input, and the primary button with its busy state. The frame (AuthShell) and the server's error (FormError) are Frameer's.
 * Based on drift@62684fe:frontend/src/features/auth/LoginForm.tsx (Submit).
 * Used by: the setup and sign-in screens.
 */
import { useId, type InputHTMLAttributes, type ReactNode } from 'react';
import { Button, Input } from '@frameer/components';
import { Loader2 } from '@/icons/chrome';

type FieldProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> & { label: string; help?: ReactNode; error?: string };

/** Frameer's labelled input, with its help line and its error read out with it (aria-describedby). */
export function Field({ label, help, error, ...input }: FieldProps) {
  const id = useId();
  const helpId = help ? `${id}-help` : undefined;
  const errorId = error ? `${id}-error` : undefined;
  const describedBy = [errorId, helpId].filter(Boolean).join(' ') || undefined;
  return (
    <div className="flex flex-col gap-1.5">
      <Input id={id} label={label} aria-invalid={error ? true : undefined} aria-describedby={describedBy} {...input} />
      {error ? (
        <p id={errorId} className="text-[13px] font-medium text-[var(--color-danger-fg)]">
          {error}
        </p>
      ) : null}
      {help ? (
        <p id={helpId} className="text-[13px] text-[var(--ink-2)]">
          {help}
        </p>
      ) : null}
    </div>
  );
}

/** The primary button; `disabled` holds it back until the fields are filled, and it is always off while busy. */
export function Submit({ busy, busyLabel, children, disabled = false }: { busy: boolean; busyLabel: string; children: string; disabled?: boolean }) {
  return (
    <Button type="submit" variant="primary" size="md" className="w-full" disabled={busy || disabled} aria-busy={busy}>
      {busy ? (
        <>
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          {busyLabel}
        </>
      ) : (
        children
      )}
    </Button>
  );
}
