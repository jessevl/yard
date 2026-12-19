/**
 * @file MovePlanDialog.tsx
 * @description The plan sheet of a move as three steps: From (the folder, its files and size), To (the disks it can go to as radio cards, the others listed with the reason; changing the choice plans again) and While it moves (how long, which app stops, what the disk has free after, "Check every file after copying", which also plans again). It asks Yard for the plan (a dry run, nothing is written) and shows the problems in plain words. "Move" stays off until the plan's space check passes; then it starts the move, which runs on in the background and shows on the app's tile, the disk cards and the Moves page.
 * Used by: the app's Storage tiles, panel and Settings, the part panel on Storage, the files offer and the wizard-free places that start a move.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { planMove, requestErrorMessage, startMove, type Move, type MoveRequest } from '@/api';
import { AlertTriangle, Loader2 } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { folderRequest } from '@/lib/moveRequests';
import { aboutDuration, moveDiskName, moveWhat, planBlocked, planProblems } from '@/lib/moveText';
import { useStorageMap } from '@/lib/useStorageMap';
import { useDisksStore } from '@/stores/disksStore';
import { useMovesStore } from '@/stores/movesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { Step, Steps } from '@frameer/components/ui/Steps';
import { InstallRsync } from './InstallRsync';
import { choicesFor, sentence } from './moveChoices';
import { FromBox, RepointList, ToChoices, UseFolderOffer } from './MoveStepParts';
import { SwitchButton } from './SwitchButton';

interface Props {
  /** What to plan. `options.verifyChecksum` is set here from the switch; `destDisk` from the chosen disk. */
  request: MoveRequest;
  onClose: () => void;
  /** Called with the queued move once it started. */
  onStarted?: (move: Move) => void;
}

/** "Move Lighthouse's files", "Move Lighthouse's app data", "Copy books". */
function titleOf(move: Move): string {
  const app = move.plan?.appStops[0] ?? move.app;
  if (move.kind === 'app-files') return `Move ${app}'s files`;
  if (move.kind === 'app-state') return `Move ${app}'s app data`;
  return `${move.kind === 'copy-in' ? 'Copy' : 'Move'} ${moveWhat(move)}`;
}

export function MovePlanDialog({ request, onClose, onStarted }: Props) {
  const [check, setCheck] = useState(true);
  const [dest, setDest] = useState(request.destDisk ?? '');
  const [move, setMove] = useState<Move | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const latest = useRef(0);
  const requestRef = useRef(request);
  const { map } = useStorageMap();

  // Asks for a plan; only the newest answer counts, so changing the switch or the disk while a slow dry run is going cannot show a stale plan.
  const run = useCallback((verifyChecksum: boolean, destDisk: string) => {
    const ticket = ++latest.current;
    setBusy(true);
    setError(null);
    const base = requestRef.current;
    planMove({ ...base, ...(base.kind === 'copy-in' || !destDisk ? {} : { destDisk }), options: { ...base.options, verifyChecksum, lowPriority: true } })
      .then((m) => {
        if (latest.current !== ticket) return;
        setMove(m);
        setBusy(false);
      })
      .catch((reason: unknown) => {
        if (latest.current !== ticket) return;
        setMove(null);
        setError(requestErrorMessage(reason, 'Yard could not plan this move.'));
        setBusy(false);
      });
  }, []);
  useEffect(() => {
    run(true, requestRef.current.destDisk ?? '');
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, [run]);

  const plan = move?.plan ?? null;
  const offer = plan?.useFolder;
  const planning = !move && !error;
  const source = plan?.disks.find((d) => d.role === 'source');
  const target = plan?.disks.find((d) => d.role === 'destination');
  const copyIn = move?.kind === 'copy-in';
  const verb = copyIn ? 'Copy' : 'Move';
  const blocked = planBlocked(move);
  const problems = move ? planProblems(move) : [];
  // What the move does that is worth reading: an old copy it brings up to date, an app that has no files yet.
  const sayings = [...(plan?.reuses ?? []).map((r) => r.message), ...(plan?.notes ?? [])];
  const sourceName = move ? moveDiskName(move, move.sourceDisk) : '';
  const destName = move ? moveDiskName(move, move.destDisk) : '';
  const choices = move && !copyIn ? choicesFor(move.kind, map, source?.serial ?? move.sourceDisk) : [];

  const heading = move ? titleOf(move) : 'Planning the move';

  const pick = (serial: string) => {
    setDest(serial);
    run(check, serial);
  };

  // The files are used by more than one app: plan the move of the folder that holds them instead (it points every app at the new place).
  const planFolder = (id: string) => {
    requestRef.current = folderRequest(id, dest || move?.destDisk || '');
    run(check, requestRef.current.destDisk ?? '');
  };

  const start = async () => {
    if (!move) return;
    setStarting(true);
    setError(null);
    try {
      const started = await startMove(move.id);
      useMovesStore.getState().apply(started);
      onStarted?.(started);
      onClose();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not start this move.'));
      setStarting(false);
    }
  };

  return (
    <Dialog
      title={heading}
      onClose={onClose}
      size="xl"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={planning || busy || blocked || starting} onClick={() => void start()}>
            {starting ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
            {verb}
          </button>
        </>
      }
    >
      <p className="mb-3 text-[13px] text-[var(--ink-2)]">Nothing is copied until you press {verb}.</p>
      <div className="flex flex-col gap-3 text-[13.5px] text-[var(--ink)]" data-testid="move-plan">
        {planning ? (
          <p role="status" className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            Yard is counting the files. Nothing is written.
          </p>
        ) : null}
        {move && plan ? (
          <div aria-busy={busy} className={busy ? 'opacity-70' : undefined}>
            <Steps label="Steps of the move">
              <Step state="done" title={`From ${sourceName}`}>
                <FromBox move={move} />
              </Step>
              <Step state="current" title={`To ${destName}`}>
                {choices.length > 0 ? (
                  <ToChoices choices={choices} selected={dest || move.destDisk} busy={busy || starting} onPick={pick} />
                ) : (
                  <p className="rounded-2xl bg-[var(--paper-2)] px-3 py-2.5 text-[13px]">
                    <b className="font-semibold">{destName}</b>
                    {target ? <span className="text-[var(--ink-2)]"> · {formatBytes(target.freeBefore)} free</span> : null}
                  </p>
                )}
                {sayings.length > 0 ? (
                  <ul aria-label="About this move" className="m-0 flex list-none flex-col gap-1.5 p-0">
                    {sayings.map((line) => (
                      <li key={line} className="rounded-2xl bg-[var(--paper-2)] px-3 py-2.5 text-[13px] text-[var(--ink-2)]">
                        {line}
                      </li>
                    ))}
                  </ul>
                ) : null}
                {problems.length > 0 ? (
                  <ul role="alert" aria-label="Problems" className="m-0 flex list-none flex-col gap-1.5 p-0">
                    {problems.map((problem) => (
                      <li key={problem} className="flex items-start gap-2 rounded-2xl px-3 py-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
                        <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
                        {problem}
                      </li>
                    ))}
                  </ul>
                ) : null}
                {offer ? <UseFolderOffer folder={offer} disabled={busy || starting} onUse={() => planFolder(offer.id)} /> : null}
                {plan.rsyncMissing ? <InstallRsync onInstalled={() => run(check, dest)} /> : null}
              </Step>
              <Step state="todo" title="While it moves">
                <Facts>
                  <Fact label="Takes">{sentence(aboutDuration(plan.estimateSeconds))}</Fact>
                  {plan.conflicts > 0 ? <Fact label="Already there, different">{plan.conflicts.toLocaleString('en-GB')}</Fact> : null}
                  {(plan.repoints ?? []).length === 0
                    ? plan.appStops.map((app) => (
                        <Fact key={app} label={`${app} stops`}>
                          Only at the end, then starts again
                        </Fact>
                      ))
                    : null}
                  {target ? <Fact label={`${target.name} after the move`}>{formatBytes(target.freeAfter)} free</Fact> : null}
                  <Fact label={<label htmlFor="move-check-after" className="cursor-pointer">Check every file after copying</label>}>
                    <SwitchButton
                      id="move-check-after"
                      label="Check every file after copying"
                      checked={check}
                      disabled={starting}
                      onChange={(next) => {
                        setCheck(next);
                        run(next, dest);
                      }}
                    />
                  </Fact>
                </Facts>
                <RepointList repoints={plan.repoints ?? []} />
                <p className="text-[12.5px] text-[var(--ink-2)]">{copyIn ? 'The files you copy from are not changed.' : `The old copy stays on ${sourceName} until you remove it.`}</p>
              </Step>
            </Steps>
          </div>
        ) : null}
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}
