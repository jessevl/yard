/**
 * @file PrebuiltPage.tsx
 * @description Pre-built apps: the "Yard apps" group (Harbour, Drift, Lighthouse, Reel) and, once it has entries, a "Media" group. A row has the app's picture, one line, its state with an icon and a word, where its databases and files live, and Open or Install. Install opens the existing suite install (the answers) with the placement line and a "Change" for the Files disk. The catalogue is a fixed list inside Yard: nothing is fetched, nothing can be added.
 * Used by: the /apps/prebuilt route.
 */
import { useState } from 'react';
import { AppLink } from '@frameer/shell/AppLink';
import { StageCrumb } from '@frameer/shell/StageParts';
import { isSuiteId, type Move, type PrebuiltEntry, type SuiteApp } from '@/api';
import { ExternalLink, Loader2 } from '@/icons/chrome';
import { placementLine, prebuiltStatus } from '@/lib/prebuiltText';
import { suiteFormProblem } from '@/lib/suiteForm';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { suiteAddress, useSuiteStore, withoutAddress } from '@/stores/suiteStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { MediaGroup } from './media/MediaGroup';
import { PlacementChange } from '@/ui/PlacementChange';
import { PrebuiltRow } from '@/ui/PrebuiltRow';
import { SuiteAnswers } from '@/ui/SuiteAnswers';
import { SuiteAppStatus } from '@/ui/SuiteAppStatus';
import { usePrebuilt } from '@/ui/usePrebuilt';
import { useMoves } from '@/lib/useMoves';
import { FilesSplitOffer } from '@/ui/FilesSplitOffer';

export function PrebuiltPage() {
  usePrebuilt();
  const moves = useMoves();
  const { entries, loaded, error } = useCatalogueStore();
  const yard = entries.filter((e) => e.section === 'yard');
  const media = entries.filter((e) => e.section === 'media');

  return (
    <Page testId="prebuilt-page">
      <StageCrumb label="Pre-built apps" />
      <PageHeader
        title="Pre-built apps"
        sub="Apps that come with Yard, set up and kept up to date for you."
        actions={
          <AppLink href="/apps" className={OUTLINE_BUTTON}>
            Back to apps
          </AppLink>
        }
      />
      <ErrorLine message={error} />
      {loaded && yard.length > 0 ? (
        <Group title="Yard apps" id="prebuilt-yard">
          {yard.map((e) => (
            <YardRow key={e.id} entry={e} moves={moves} />
          ))}
        </Group>
      ) : null}
      {loaded && media.length > 0 ? <MediaGroup entries={media} /> : null}
    </Page>
  );
}

function Group({ title, id, sub, children }: { title: string; id: string; sub?: string; children: React.ReactNode }) {
  return (
    <section aria-labelledby={id} className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-4 pb-1 pt-3.5">
      <h2 id={id} className="text-[15px] font-semibold text-[var(--ink)]">
        {title}
      </h2>
      {sub ? <p className="text-[12.5px] text-[var(--ink-2)]">{sub}</p> : null}
      <ul className="mt-2 flex flex-col">{children}</ul>
    </section>
  );
}

/** A Yard app: the suite install and setup flow behind a catalogue row. */
function YardRow({ entry, moves }: { entry: PrebuiltEntry; moves: readonly Move[] | null }) {
  const { apps, form, hosts, hostsLoaded, links, installing, installErrors } = useSuiteStore();
  const disks = useCatalogueStore((s) => s.disks);
  const [asking, setAsking] = useState(false);
  const [showProblem, setShowProblem] = useState(false);
  const [manage, setManage] = useState(false);
  const app: SuiteApp | undefined = apps.find((a) => a.id === entry.id);
  const id = entry.id;
  if (!isSuiteId(id)) return null;
  const installed = entry.state !== 'not-installed';
  const problem = suiteFormProblem(form);
  const link = links[id];
  const noAddress = withoutAddress(id, { hosts, hostsLoaded });
  // What needs the person's eye shows without a click: a setup link to open, a failed start, a claim in progress.
  const open = manage || link !== undefined || app?.state === 'failed' || app?.state === 'deploying' || app?.claim === 'pending' || (entry.state === 'running' && noAddress);
  const placement = placementLine(entry.placement);

  const start = async () => {
    if (problem) {
      setShowProblem(true);
      return;
    }
    setShowProblem(false);
    if (await useSuiteStore.getState().install(id)) {
      setAsking(false);
      await useCatalogueStore.getState().load();
    }
  };

  const action = installed ? (
    <div className="flex items-center gap-2">
      {entry.state === 'running' && !noAddress ? (
        <a href={suiteAddress(id, hosts)} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON}>
          Open
          <span className="sr-only"> {entry.name}</span>
          <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
        </a>
      ) : null}
      <button type="button" className={OUTLINE_BUTTON} aria-expanded={open} aria-label={`Set up and manage ${entry.name}`} onClick={() => setManage(!open)}>
        Manage
      </button>
    </div>
  ) : asking ? null : (
    <button type="button" className={CORAL_BUTTON} disabled={installing !== null} aria-label={`Install ${entry.name}`} onClick={() => setAsking(true)}>
      Install
    </button>
  );

  return (
    <PrebuiltRow id={id} name={entry.name} summary={entry.summary} status={prebuiltStatus(entry.state, entry.waitingFor)} placement={placement} action={action}>
      {asking && !installed ? (
        <div className="flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-3">
          <SuiteAnswers />
          <PlacementChange placement={entry.placement} disks={disks} />
          {showProblem && problem ? <ErrorLine message={problem} /> : null}
          <ErrorLine message={installErrors[id]} />
          <div className="flex items-center gap-2">
            <button type="button" className={CORAL_BUTTON} disabled={installing !== null} aria-busy={installing === id} onClick={() => void start()}>
              {installing === id ? (
                <>
                  <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                  Installing…
                </>
              ) : (
                `Install ${entry.name}`
              )}
            </button>
            <button type="button" className={OUTLINE_BUTTON} disabled={installing !== null} onClick={() => setAsking(false)}>
              Cancel
            </button>
          </div>
        </div>
      ) : null}
      {installed ? <FilesSplitOffer slug={id} name={entry.name} placement={entry.placement} disks={disks} moves={moves} /> : null}
      {installed && open && app ?<SuiteAppStatus app={app} address={suiteAddress(id, hosts)} link={link} email={form.email.trim()} /> : null}
    </PrebuiltRow>
  );
}
