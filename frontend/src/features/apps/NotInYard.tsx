/**
 * @file NotInYard.tsx
 * @description What the Compose and Settings tabs say for an app whose compose file Yard does not hold: an app Yard did not start (with an Adopt button when it is a compose project in one folder, and the reason when it is not), or a managed app whose file is missing from Yard's folder (said in words, with no raw file error). The app keeps running; logs, updates and Docker details keep working. Adopt opens the same dialog as the Apps list.
 * Used by: ComposeTab (through AppDetailPage) and SettingsTab.
 */
import { useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import type { App } from '@/api';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { useAppsStore } from '@/stores/appsStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { AdoptDialog } from './AdoptDialog';

export function NotInYard({ app, what }: { app: App; what: 'compose file' | 'settings' }) {
  const router = useRouter();
  const [adopting, setAdopting] = useState(false);
  const adopt = !app.managed && app.adoptable;
  const title = app.managed ? `${app.name}’s compose file is not in Yard’s folder` : `Adopt ${app.name} to use its ${what} here`;
  const body = app.managed
    ? `Yard manages this app but cannot find its compose file, so the ${what} cannot be shown. The app keeps running. Its logs, updates and history still work here.`
    : adopt
      ? `Yard did not start ${app.name}, so it holds no compose file for it. Adopt it and Yard keeps and edits the file for you; nothing restarts.`
      : `Yard did not start ${app.name} and it cannot be adopted: only compose projects started from one file in one folder can be. Its logs and Docker details are still here.`;
  return (
    <>
      <EmptyState kind="recent" title={title} action={adopt ? <button type="button" className={CORAL_BUTTON} onClick={() => setAdopting(true)}>Adopt</button> : undefined}>
        {body}
      </EmptyState>
      {adopting ? (
        <AdoptDialog
          app={app}
          onClose={() => setAdopting(false)}
          onAdopted={(slug) => {
            setAdopting(false);
            void useAppsStore.getState().loadList();
            router.history.push(`/apps/${slug}`);
          }}
        />
      ) : null}
    </>
  );
}
