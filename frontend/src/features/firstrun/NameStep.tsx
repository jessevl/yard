/**
 * @file NameStep.tsx
 * @description Wizard step 1: what the server is called and its time zone. Before the first admin exists the answer is only a draft (only an admin may change the host); once signed in it is saved through hostnamed and timedated, and Yard's own `<name>.local` follows the new host name. The person types a display name; the address (host name) is derived from it and can be edited.
 * Used by: SetupWizard.
 */
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { getIdentity, requestErrorMessage, saveIdentity } from '@/api';
import { browserTimezones, hostnameFor, validHostname } from '@/lib/wizardSteps';
import { useWizardStore } from '@/stores/wizardStore';
import { FormError } from '@frameer/shell/AuthShell';
import { SelectField, TextField } from '@/ui/fields';
import { StepActions, StepFrame } from './StepFrame';

interface Props {
  /** An admin exists: save to the host. Otherwise the answer is kept as a draft. */
  signedIn: boolean;
  /** Shown when applying the draft failed. */
  applyError?: string | null;
  onDone: () => void;
  onSkip: () => void;
}

/** A real name to start from, so the field never shows a hint that looks like a value. */
const SUGGESTED_NAME = 'Home server';

export function NameStep({ signedIn, applyError = null, onDone, onSkip }: Props) {
  const draft = useWizardStore((s) => s.draft);
  const setDraft = useWizardStore((s) => s.setDraft);
  const mark = useWizardStore((s) => s.mark);
  const browser = useMemo(() => browserTimezones(), []);
  const saved = draft && !draft.skipped ? draft : null;

  const [prettyName, setPrettyName] = useState(saved?.prettyName ?? SUGGESTED_NAME);
  const [hostname, setHostname] = useState(saved?.hostname ?? hostnameFor(SUGGESTED_NAME));
  const [hostEdited, setHostEdited] = useState(false);
  const [timezone, setTimezone] = useState(saved?.timezone ?? browser.own);
  const [zones, setZones] = useState<string[]>(browser.zones);
  const [error, setError] = useState<string | null>(applyError);
  const [busy, setBusy] = useState(false);

  // Signed in: start from what the host has (unless a draft is waiting), and offer the zones the host knows.
  useEffect(() => {
    if (!signedIn) return;
    let live = true;
    getIdentity()
      .then((identity) => {
        if (!live) return;
        setZones(identity.timezones.length > 0 ? identity.timezones : browser.zones);
        if (saved) return;
        setPrettyName(identity.prettyName || identity.hostname);
        setHostname(identity.hostname);
        setHostEdited(true);
        setTimezone(identity.timezone);
      })
      .catch((reason: unknown) => live && setError(requestErrorMessage(reason, 'Yard could not read the server name.')));
    return () => {
      live = false;
    };
    // The draft only seeds the first render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [signedIn]);

  const changeName = (value: string) => {
    setPrettyName(value);
    if (!hostEdited) setHostname(hostnameFor(value));
  };

  const hostError = hostname !== '' && !validHostname(hostname) ? 'Use lowercase letters, numbers and hyphens, up to 63 characters.' : undefined;
  const ready = prettyName.trim() !== '' && validHostname(hostname) && timezone !== '';

  const submit = async (event?: FormEvent) => {
    event?.preventDefault();
    if (!ready) {
      setError('Give the server a name and a time zone.');
      return;
    }
    setError(null);
    if (!signedIn) {
      setDraft({ prettyName: prettyName.trim(), hostname, timezone });
      onDone();
      return;
    }
    setBusy(true);
    try {
      const answer = await saveIdentity({ prettyName: prettyName.trim(), hostname, timezone });
      setDraft(null);
      await mark('name', 'done');
      if (answer.warning) setError(answer.warning);
      else onDone();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not set the name and time zone.'));
    } finally {
      setBusy(false);
    }
  };

  const skip = () => {
    setDraft(signedIn ? null : { skipped: true });
    onSkip();
  };

  return (
    <StepFrame title="Name this server" intro="The name shows in Yard and on your network. The time zone sets when schedules and alerts happen.">
      <form noValidate onSubmit={(event) => void submit(event)} className="flex flex-col gap-[18px]">
        <FormError message={error} />
        <div className="grid max-w-[560px] gap-4 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <TextField label="Name" name="name" value={prettyName} onChange={(e) => changeName(e.target.value)} autoFocus maxLength={64} />
          </div>
          <TextField
            label="Address on your network"
            name="hostname"
            value={hostname}
            onChange={(e) => {
              setHostEdited(true);
              setHostname(e.target.value.toLowerCase());
            }}
            error={hostError}
            help={hostname && !hostError ? `Yard opens at https://${hostname}.local` : 'One word, no spaces.'}
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
          />
          <SelectField label="Time zone" name="timezone" value={timezone} onChange={(e) => setTimezone(e.target.value)}>
            {zones.map((zone) => (
              <option key={zone} value={zone}>
                {zone.replace(/_/g, ' ')}
              </option>
            ))}
          </SelectField>
        </div>
        {/* Enter submits; the visible actions are below. */}
        <button type="submit" hidden />
        <StepActions onSkip={skip} onContinue={() => void submit()} busy={busy} busyLabel="Saving…" />
      </form>
    </StepFrame>
  );
}
