/**
 * @file AppStep.tsx
 * @description Wizard step 6: "Which apps do you want?". Harbour, Drift, Lighthouse and Reel, each with one line on what it does; the person answers the household's name once. One app that can't be installed does not hold back the others: after the last install the step shows each app's one-time link, "Open Harbour to finish its setup", and why an app is missing, with Try again. When an app did not start, a "Private images" section takes a registry sign-in, for a fork with private images. Any other app is a compose file under Apps > New app. Skipping is always possible.
 * Used by: SetupWizard.
 */
import { useEffect, useState } from 'react';
import { Link } from '@tanstack/react-router';
import type { Placement, SuiteId } from '@/api';
import { friendlyDiskName } from '@/lib/diskName';
import { suiteFormProblem } from '@/lib/suiteForm';
import { suiteAddress, suiteBusy, useSuiteStore } from '@/stores/suiteStore';
import { useWizardStore } from '@/stores/wizardStore';
import { Check } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { filesDisks, placementLine } from '@/lib/prebuiltText';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { PlacementChange } from '@/ui/PlacementChange';
import { PrebuiltMark, PrebuiltRow } from '@/ui/PrebuiltRow';
import { FormError } from '@frameer/shell/AuthShell';
import { SuiteAnswers } from '@/ui/SuiteAnswers';
import { RegistrySignIns } from '@/ui/RegistrySignIns';
import { SuiteAppStatus } from '@/ui/SuiteAppStatus';
import { useSuite } from '@/ui/useSuite';
import { StepActions, StepFrame } from './StepFrame';

export function AppStep({ onDone, onSkip }: { onDone: () => void; onSkip: () => void }) {
  useSuite();
  const mark = useWizardStore((s) => s.mark);
  const { apps, loaded, error, form, hosts, links, installing, installErrors } = useSuiteStore();
  const [chosen, setChosen] = useState<Partial<Record<SuiteId, boolean>>>({});
  const [running, setRunning] = useState(false);
  const [showProblem, setShowProblem] = useState(false);

  // Links are secrets: they live in the store only while this step is open.
  useEffect(() => () => useSuiteStore.getState().reset(), []);
  const disks = useCatalogueStore((s) => s.disks);
  useEffect(() => {
    void useCatalogueStore.getState().loadDisks();
  }, []);
  // Files go where the person put them in the disks step, not to whichever disk has the most room.
  const chosenSerial = useWizardStore((s) => s.filesDisk);
  const chosenDisk = chosenSerial ? disks.find((d) => d.serial === chosenSerial) : undefined;
  const chosenReady = chosenDisk ? filesDisks(disks).some((d) => d.serial === chosenDisk.serial) : false;
  const setFiles = useSuiteStore((s) => s.setFiles);
  const filesChoice = useSuiteStore((s) => s.files);
  useEffect(() => {
    if (chosenSerial && chosenReady && !filesChoice.filesDisk && !filesChoice.keepFilesWithState) setFiles({ filesDisk: chosenSerial });
  }, [chosenSerial, chosenReady, filesChoice, setFiles]);
  const withChosen = (p: Placement | undefined): Placement | undefined => (p && p.state && chosenDisk && chosenReady && chosenDisk.serial !== p.state.serial ? { ...p, files: { serial: chosenDisk.serial, name: chosenDisk.name } } : p);
  const chosenNote = chosenDisk && !chosenReady ? `You chose ${friendlyDiskName({ ...chosenDisk, name: chosenDisk.model ? undefined : chosenDisk.name })} for Files, but it is not ready yet, so Yard uses another disk for now. You can move the files in Storage.` : null;

  const todo = apps.filter((a) => !a.installed);
  const picked = todo.filter((a) => chosen[a.id]);
  const problem = suiteFormProblem(form);
  const haveInstalled = apps.some((a) => a.installed);

  const installPicked = async () => {
    if (problem) {
      setShowProblem(true);
      return;
    }
    setShowProblem(false);
    // One after the other: each install is a deploy job on the box.
    let installed = haveInstalled;
    for (const app of picked) {
      if (await useSuiteStore.getState().install(app.id)) installed = true;
    }
    if (installed) setRunning(true);
  };

  const finish = () => void mark('app', 'done').then(onDone);

  if (!loaded) {
    return (
      <StepFrame title="Which apps do you want?" intro="Reading what Yard has…">
        <span role="status" className="text-[13.5px] text-[var(--ink-2)]">
          Reading what Yard has…
        </span>
      </StepFrame>
    );
  }

  if (running || (apps.length > 0 && todo.length === 0)) {
    return (
      <StepFrame title="Your apps" intro="Open each app once to finish its setup. After that you sign in to it with your Yard account.">
        <ul className="flex max-w-[640px] flex-col gap-2">
          {apps
            .filter((a) => a.installed)
            .map((app) => (
              <li key={app.id} className="flex flex-col gap-2 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-3">
                <div className="flex items-center gap-3">
                  <PrebuiltMark id={app.id} name={app.name} size={52} />
                  <b className="min-w-0 text-[14px] font-semibold text-[var(--ink)]">{app.name}</b>
                </div>
                <SuiteAppStatus app={app} address={suiteAddress(app.id, hosts)} link={links[app.id]} email={form.email.trim()} detailsLink={false} />
              </li>
            ))}
          {todo
            .filter((a) => installErrors[a.id] || installing === a.id)
            .map((app) => (
              <li key={app.id} className="flex flex-col gap-2 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-3">
                <div className="flex items-center gap-3">
                  <PrebuiltMark id={app.id} name={app.name} size={52} />
                  <b className="min-w-0 text-[14px] font-semibold text-[var(--ink)]">{app.name}</b>
                  <span className="text-[13px] text-[var(--ink-2)]">Not installed</span>
                </div>
                <FormError message={installErrors[app.id] || null} />
                <button type="button" className={`${OUTLINE_BUTTON} self-start`} disabled={installing !== null} onClick={() => void useSuiteStore.getState().install(app.id)} aria-label={`Try again to install ${app.name}`}>
                  {installing === app.id ? 'Installing…' : 'Try again'}
                </button>
              </li>
            ))}
        </ul>
        {apps.some((a) => a.state === 'failed') ? <PrivateImages /> : null}
        <p className="text-[12.5px] text-[var(--ink-2)]">
          Any other app is a compose file:{' '}
          <Link to="/apps/new" search={{ mode: 'compose' }} className="text-[var(--coral-ink)] underline">
            Apps, New app
          </Link>
          .
        </p>
        <StepActions onContinue={finish} continueLabel="Finish" disabled={suiteBusy(apps) || installing !== null} />
      </StepFrame>
    );
  }

  return (
    <StepFrame title="Which apps do you want?" intro="Yard downloads and sets up the ones you tick. You can add the others later under Apps.">
      <ul className="flex max-w-[640px] flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5">
        {apps.map((app) => {
          const id = `suite-${app.id}`;
          return (
            <PrebuiltRow
              key={app.id}
              id={app.id}
              name={app.name}
              summary={app.summary}
              hideState
              placement={placementLine(withChosen(app.placement), { wizard: true, disks })}
              lead={
                app.installed ? (
                  <Check className="h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} />
                ) : (
                  <input id={id} type="checkbox" aria-label={app.name} className="h-4 w-4 flex-shrink-0 accent-[var(--coral-strong)]" checked={chosen[app.id] === true} disabled={installing !== null} onChange={(e) => setChosen((c) => ({ ...c, [app.id]: e.target.checked }))} />
                )
              }
              badge={app.installed ? <span className="text-[13px] text-[var(--ink-2)]">Installed</span> : null}
            >
              <FormError message={installErrors[app.id] || null} />
            </PrebuiltRow>
          );
        })}
      </ul>
      {chosenNote ? <p className="text-[12.5px] text-[var(--ink-2)]">{chosenNote}</p> : null}
      {picked.length > 0 && filesDisks(disks).length > 0 ? <PlacementChange placement={withChosen(picked[0]?.placement)} disks={disks} wizard /> : null}
      {picked.length > 0 ? <SuiteAnswers submitted={showProblem} /> : null}
      <FormError message={error} />
      <StepActions
        // After a reload some apps are already installed: nothing ticked means "I am done", not "skip".
        onSkip={haveInstalled && picked.length === 0 ? undefined : onSkip}
        onContinue={() => (haveInstalled && picked.length === 0 ? finish() : void installPicked())}
        continueLabel={picked.length > 1 ? `Install ${picked.length} apps` : picked.length === 1 ? `Install ${picked[0]?.name ?? ''}` : haveInstalled ? 'Finish' : 'Install'}
        busy={installing !== null}
        busyLabel="Installing…"
        disabled={picked.length === 0 && !haveInstalled}
      />
    </StepFrame>
  );
}

/** A registry sign-in, for a fork whose images are private: shown only after an app failed to start. */
function PrivateImages() {
  return (
    <details open className="max-w-[640px] rounded-[var(--radius-list)] border border-[var(--line)] px-3.5 py-3">
      <summary className="cursor-pointer text-[13.5px] font-[550] text-[var(--ink)]">Private images</summary>
      <div className="mt-3 flex flex-col gap-3">
        <p className="text-[13px] text-[var(--ink-2)]">If an app's image is private, sign in to its registry first. For ghcr.io: your GitHub user name and a classic token with read:packages. The token is sealed on this server.</p>
        <RegistrySignIns />
      </div>
    </details>
  );
}
