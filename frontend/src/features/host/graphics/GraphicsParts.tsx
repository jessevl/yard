/**
 * @file GraphicsParts.tsx
 * @description The graphics card on the settings pages: its row in Host › Compass (its state in a word, the one action it needs, the sentence under the group), the same state at the foot of the card in Host › Hardware, and the dialogs both open: what "Set up graphics card" installs, the setup's log, and the restart it needs.
 * Used by: CompassPage, HardwarePage, HardwareCards.
 */
import { useEffect, useState } from 'react';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { StatusRow } from '@frameer/settings';
import { getGraphicsPlan, requestErrorMessage, type GraphicsPlan, type GraphicsStatus } from '@/api';
import { formatBytes } from '@/lib/format';
import { isSettingUp, useGraphicsStore } from '@/stores/graphicsStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { HostJobDialog } from '../HostJobDialog';
import { RestartDialog } from '../RestartDialog';
import { graphicsView, needsWords } from './graphicsText';

const LINK = 'self-start rounded-[4px] font-medium text-[var(--ink-2)] underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] max-sm:min-h-11';

/** The card's row; nothing without a card, or when it simply works. */
export function GraphicsRow({ status, compact }: { status: GraphicsStatus | null; compact: boolean }) {
  const open = useGraphicsStore((s) => s.open);
  if (!status?.card || !needsWords(status)) return null;
  const view = graphicsView(status);
  const { action } = view;
  return (
    <StatusRow
      line="monitor"
      label="Graphics card"
      hint={status.card.name}
      tone={view.tone}
      status={compact ? (view.short ?? view.word) : view.word}
      action={action?.label}
      actionName={action?.name}
      onAction={action ? () => open(action.opens) : undefined}
      testId="row-graphics"
    />
  );
}

/** The sentence that goes with the row, for the foot of its group. */
export function GraphicsNote({ status }: { status: GraphicsStatus }) {
  return (
    <span className="flex flex-col gap-1" data-testid="graphics-note">
      <span role="status">{graphicsView(status).text}</span>
      <FailedLog status={status} />
    </span>
  );
}

function FailedLog({ status }: { status: GraphicsStatus }) {
  if (!status.job || isSettingUp(status)) return null;
  return (
    <button type="button" className={LINK} onClick={() => useGraphicsStore.getState().open('log')}>
      Show what happened
    </button>
  );
}

/** The state at the foot of the card on Hardware. */
export function GraphicsFoot({ status }: { status: GraphicsStatus }) {
  const open = useGraphicsStore((s) => s.open);
  const view = graphicsView(status);
  const { action } = view;
  return (
    <div className="flex flex-col gap-2 text-[12.5px] text-[var(--ink-2)]" data-testid="graphics-foot">
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <span className="text-[13px]">
          <StatusWord tone={view.tone}>{view.word}</StatusWord>
        </span>
        {action ? (
          <button type="button" className={OUTLINE_BUTTON} aria-label={action.name} onClick={() => open(action.opens)}>
            {action.label}
          </button>
        ) : null}
      </div>
      <p role="status">{view.text}</p>
      <FailedLog status={status} />
    </div>
  );
}

function installs(plan: GraphicsPlan): string {
  const driver = plan.driver ? `NVIDIA driver ${plan.driver}` : 'NVIDIA driver';
  const toolkit = plan.packages.length === 0 || plan.packages.includes('nvidia-container-toolkit');
  return [plan.needsDriver ? driver : '', toolkit ? 'NVIDIA Container Toolkit' : ''].filter(Boolean).join(' and ');
}

function SetupDialog({ card, onClose }: { card: string; onClose: () => void }) {
  const [plan, setPlan] = useState<GraphicsPlan | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let gone = false;
    getGraphicsPlan().then(
      (p) => !gone && setPlan(p),
      (reason) => !gone && setError(requestErrorMessage(reason, 'Yard could not work out what to install.')),
    );
    return () => {
      gone = true;
    };
  }, []);

  const go = async () => {
    setBusy(true);
    setError(await useGraphicsStore.getState().setUp());
    setBusy(false);
  };

  return (
    <Dialog
      title="Set up graphics card"
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy || !plan || plan.problem !== ''} onClick={() => void go()}>
            {busy ? 'Starting…' : 'Set up'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3.5 pb-2 pt-1 text-[13.5px] text-[var(--ink)]" data-testid="graphics-setup">
        <p>Yard installs what the {card} needs to work for apps, so Compass can run on it.</p>
        {plan ? (
          <Facts>
            <Fact label="Installs">{installs(plan)}</Fact>
            <Fact label="Download">{plan.download > 0 ? `About ${formatBytes(plan.download)}` : 'A few hundred MB'}</Fact>
            {plan.addsSource ? <Fact label="Adds">NVIDIA’s package source</Fact> : null}
            <Fact label="Afterwards">The server must restart</Fact>
          </Facts>
        ) : error ? null : (
          <p role="status" className="text-[var(--ink-2)]">
            Looking up what this server needs…
          </p>
        )}
        <p className="text-[12.5px] text-[var(--ink-2)]">
          This takes a few minutes and your apps keep running. Yard does not restart the server by itself: you choose when. After the restart, Compass moves to the card.
        </p>
        <ErrorLine message={error ?? plan?.problem} />
      </div>
    </Dialog>
  );
}

/** The dialogs, once per page. */
export function GraphicsDialogs() {
  const { status, dialog, jobId, open, close } = useGraphicsStore();
  const { run, offline } = useHostUpdatesStore();
  const restarting = run?.kind === 'restart';

  // The restart's own progress: Yard goes away with the server, and the reads carry on until it is back.
  useEffect(() => {
    if (!restarting && !offline) return;
    const timer = setInterval(() => void useHostUpdatesStore.getState().load(), 3000);
    return () => clearInterval(timer);
  }, [restarting, offline]);

  if (restarting && run) {
    return (
      <HostJobDialog
        run={run}
        offline={offline}
        onClose={() => {
          useHostUpdatesStore.getState().closeRun();
          close();
        }}
      />
    );
  }
  if (dialog === 'setup') return <SetupDialog card={status?.card?.name ?? 'card'} onClose={close} />;
  if (dialog === 'log' && jobId) return <HostJobDialog run={{ kind: 'graphics', jobId }} offline={false} next={{ label: 'Restart…', onClick: () => open('restart') }} onClose={close} />;
  if (dialog === 'restart') return <RestartDialog reasons={[]} onClose={close} />;
  return null;
}
