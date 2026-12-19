/**
 * @file RouteEditor.tsx
 * @description The route editor, drawn for the side panel: the name (with the addresses it gets), where it goes (an app and a port), who can open it (two plain options: people signed in to Yard, or anyone on your network and tailnet) and the internet as one switch that opens the "Open to the internet" sheet. Every route answers at home and on the tailnet, so there are no switches for those. A suite app is always behind Yard sign-in; a public app of another kind has Yard sign-in (through Sign in from the internet) or its own login. A new route has the lock on. Delete route (red) asks for the route's name first. The server checks everything again; its message is shown as it came.
 * Used by: RoutesTab, inside the shell's side panel.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, type Route } from '@/api';
import { Globe, Home, Send } from '@/icons/chrome';
import { useLocalNamesOff, useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PanelSection } from '@/ui/Property';
import { DeleteRouteDialog } from './DeleteRouteDialog';
import { useDomainOf } from './domainName';
import { Field, Option, SwitchRow } from './fields';
import { GoesToPicker } from './GoesToPicker';
import { OpenSheet } from './OpenSheet';
import { emptyForm, formProblem, fullHost, isLocalName, isSuiteApp, toForm, toInput, type RouteForm } from './routeForm';

interface RouteEditorProps {
  /** The route being edited; none for a new one. */
  route: Route | null;
  /** Fills a new route's name and target (an app's page can offer its own). */
  preset?: Partial<RouteForm>;
  onClose: () => void;
}

export function RouteEditor({ route, preset, onClose }: RouteEditorProps) {
  const [form, setForm] = useState<RouteForm>(() => (route ? toForm(route) : { ...emptyForm(), ...preset }));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [sheet, setSheet] = useState(false);
  const gateOn = useNetworkStore((s) => s.gate?.enabled ?? false);

  const set = (change: Partial<RouteForm>) => setForm((current) => ({ ...current, ...change }));
  const host = fullHost(form.host);
  const domain = useDomainOf()(host);
  const localOff = useLocalNamesOff();
  const suite = isSuiteApp(form.app);
  const problem = formProblem(form, route ?? undefined, gateOn);

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (problem) return;
    setSaving(true);
    setError(null);
    try {
      await useNetworkStore.getState().save(route?.id ?? null, toInput(form));
      onClose();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save the route.'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={(event) => void save(event)} aria-label={route ? `Route ${route.host}` : 'New route'} className="flex flex-col gap-4 p-[18px]">
      <PanelSection title="Route">
        <Field
          label="Name"
          placeholder="photos"
          autoCapitalize="none"
          spellCheck={false}
          help={!host ? 'A short name like photos.' : undefined}
          value={form.host}
          onChange={(name) => set({ host: name })}
        />
        {host ? (
          <ul className="flex flex-col gap-1.5 text-[12.5px] text-[var(--ink-2)]" aria-label="Addresses">
            {isLocalName(host) ? (
              <>
                {domain ? (
                  <li className="flex items-center gap-2">
                    <Send className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>
                      <span className="font-mono text-[var(--ink)]">{domain}</span> home and away
                    </span>
                  </li>
                ) : null}
                {domain && localOff ? null : (
                  <li className="flex items-center gap-2">
                    <Home className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>
                      <span className="font-mono text-[var(--ink)]">{host}</span> home, also offline
                    </span>
                  </li>
                )}
              </>
            ) : (
              <li className="flex items-center gap-2">
                <Globe className="h-3.5 w-3.5" aria-hidden="true" />
                <span>
                  <span className="font-mono text-[var(--ink)]">{host}</span> a name on your own domain
                </span>
              </li>
            )}
          </ul>
        ) : null}
        <GoesToPicker app={form.app} target={form.target} onChange={(next) => set(next)} />
      </PanelSection>

      <PanelSection title="Who can open it">
        <div role="radiogroup" aria-label="Who can open it" className="grid gap-1.5">
          <Option on={form.forwardAuth || suite} disabled={suite} title="People signed in to Yard" onPick={() => set({ forwardAuth: true })}>
            {suite ? 'Always, for a suite app: whoever has the app under People.' : 'Admins, and the people you choose in Access.'}
          </Option>
          <Option on={!form.forwardAuth && !suite} disabled={suite} title="Anyone on your network and tailnet" onPick={() => set({ forwardAuth: false })}>
            For apps whose own clients connect directly.
          </Option>
        </div>
        {form.public && !suite && form.forwardAuth && !gateOn ? <p className="text-[12.5px] text-[var(--ink-2)]">On the internet Yard sign-in needs Sign in from the internet, or the app’s own login guards it.</p> : null}
        {suite ? (
          <SwitchRow
            label="Let share links, sync and Cast through"
            description="Share links, calendar and file sync and Cast streams use the app’s own key, so they skip Yard’s sign-in on these paths only. Off by default."
            checked={form.keyedDoors}
            onChange={(keyedDoors) => set({ keyedDoors })}
          />
        ) : null}
      </PanelSection>

      <div className="flex items-center gap-3 rounded-2xl bg-[var(--paper-2)] p-3">
        <span aria-hidden="true" className="grid h-[34px] w-[34px] flex-shrink-0 place-items-center rounded-[11px] bg-[var(--paper-3)] text-[var(--ink-2)]">
          <Globe className="h-4 w-4" />
        </span>
        <div className="min-w-0 flex-1">
          <SwitchRow
            label="On the internet"
            description={form.public ? `On at ${host}` : route ? 'Off' : 'Off. Save the route first, then open it to the internet.'}
            checked={form.public}
            disabled={!form.public && !route}
            onChange={(on) => (on ? setSheet(true) : set({ public: false, forwardAuth: true }))}
          />
        </div>
      </div>

      <ErrorLine message={error} />
      {problem ? (
        <p role="status" className="text-[13px] text-[var(--ink-2)]">
          {problem}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {route ? (
          <button type="button" onClick={() => setConfirmDelete(true)} className={DANGER_BUTTON}>
            Delete route
          </button>
        ) : null}
        <span className="flex-1" />
        <button type="button" onClick={onClose} className={OUTLINE_BUTTON}>
          Cancel
        </button>
        <button type="submit" disabled={saving || problem !== ''} className={CORAL_BUTTON}>
          {saving ? 'Saving…' : 'Save'}
        </button>
      </div>
      {route && confirmDelete ? <DeleteRouteDialog route={route} onClose={() => setConfirmDelete(false)} onDeleted={onClose} /> : null}
      {sheet && route ? <OpenSheet route={route} onClose={() => setSheet(false)} onDone={onClose} /> : null}
    </form>
  );
}
