/**
 * @file useSettingsDraft.ts
 * @description The Settings tab's link to the compose draft: the services' fields as the server reads them from the draft's text, and `change`, which sends one change, puts the new compose text in the draft (the same draft the Compose tab edits and Save redeploys) and hands replaced or generated secrets to the draft's variables, which Yard seals in .env when the app is saved. Changes are sent one at a time, each on the text the one before left.
 * Used by: SettingsTab.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { applySettings, requestErrorMessage, type ServiceSettings, type SettingsChange } from '@/api';
import { useComposeStore } from '@/stores/composeStore';

export interface SettingsDraft {
  services: ServiceSettings[] | null;
  error: string | null;
  /** A change had to write the whole compose file again in Yard's layout (comments stay). */
  reformatted: boolean;
  /** Sends a change; resolves with the problem in words, or null when it was applied. */
  change: (change: SettingsChange) => Promise<string | null>;
  /** Reads the fields again from the draft's text (after a revert). */
  refresh: () => Promise<void>;
}

export function useSettingsDraft(slug: string): SettingsDraft {
  const ready = useComposeStore((s) => s.slug === slug && !s.loading && !s.loadError);
  const [services, setServices] = useState<ServiceSettings[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [reformatted, setReformatted] = useState(false);
  const queue = useRef<Promise<unknown>>(Promise.resolve());

  useEffect(() => {
    if (!ready) return;
    let alive = true;
    applySettings(useComposeStore.getState().compose)
      .then((read) => alive && setServices(read.services))
      .catch((reason: unknown) => alive && setError(requestErrorMessage(reason, 'Yard could not read the settings from the compose file.')));
    return () => {
      alive = false;
    };
  }, [ready]);

  const change = useCallback((next: SettingsChange): Promise<string | null> => {
    const run = queue.current.then(async (): Promise<string | null> => {
      const store = useComposeStore.getState();
      try {
        const result = await applySettings(store.compose, [next]);
        store.setCompose(result.compose);
        for (const variable of result.variables) store.editVariable(variable.name, { value: variable.value ?? '', generate: variable.generate === true });
        setServices(result.services);
        if (result.reformatted) setReformatted(true);
        setError(null);
        return null;
      } catch (reason) {
        const problem = requestErrorMessage(reason, 'Yard could not change this setting.');
        setError(problem);
        return problem;
      }
    });
    queue.current = run;
    return run;
  }, []);

  const refresh = useCallback(async () => {
    try {
      setServices((await applySettings(useComposeStore.getState().compose)).services);
      setReformatted(false);
      setError(null);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not read the settings from the compose file.'));
    }
  }, []);

  return { services, error, reformatted, change, refresh };
}
