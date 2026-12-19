/**
 * @file CleanUp.tsx
 * @description The Clean up menu and its confirmations: one dialog lists what can be cleaned with "could free X" each; every item opens a review that lists exactly what will go (and what is kept, and why), then asks. Volumes are data and need the typed words `delete volumes`; the others are a plain confirmation. After a prune the result says what was removed, what was skipped and why, and how much space came back.
 * Used by: DockerPage.
 */
import { useEffect, useState, type ReactNode } from 'react';
import {
  confirmVolumePrune, getPrunable, pruneBuildCache, pruneContainers, pruneImages, pruneNetworks, pruneVolumes, requestErrorMessage,
  type DockerDF, type Prunable, type PruneKind, type PruneResult,
} from '@/api';
import { CleanupPicture } from '@/pictures/cleanup';
import { cratesFor } from '@/pictures/cleanup/model';
import { formatBytes } from '@/lib/format';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { plural } from './dockerText';

export type CleanUpStep = 'containers' | 'images' | 'volumes' | 'networks' | 'buildCache';

const PHRASE = 'delete volumes';

export function CleanUpMenu({ df, onPick, onClose }: { df: DockerDF | null; onPick: (step: CleanUpStep) => void; onClose: () => void }) {
  const items: { step: CleanUpStep; title: string; text: string; free: string }[] = [
    { step: 'images', title: 'Unused images', text: 'Images no container uses. Untagged ones first.', free: df ? `could free ${formatBytes(df.images.reclaimable)}` : '' },
    { step: 'containers', title: 'Stopped containers', text: 'Containers that are not running and do not belong to an app.', free: df ? `${formatBytes(df.containers.reclaimable)} written inside them` : '' },
    { step: 'volumes', title: 'Unused volumes', text: 'Data no container uses. You will type words to confirm.', free: df ? `could free ${formatBytes(df.volumes.reclaimable)}` : '' },
    { step: 'networks', title: 'Unused networks', text: 'Networks with no container on them.', free: '' },
    { step: 'buildCache', title: 'Build cache', text: 'Layers left behind by image builds.', free: df ? `could free ${formatBytes(df.buildCache.reclaimable)}` : '' },
  ];
  return (
    <Dialog title="Clean up Docker" onClose={onClose} footer={<button type="button" className={OUTLINE_BUTTON} onClick={onClose}>Close</button>}>
      <ul className="flex flex-col divide-y divide-[var(--line)]" aria-label="What can be cleaned up">
        {items.map((item) => (
          <li key={item.step} className="flex items-center gap-3 py-2.5">
            <span className="min-w-0 flex-1">
              <span className="block text-[13.5px] font-[550]">{item.title}</span>
              <span className="block text-[12.5px] text-[var(--ink-2)]">
                {item.text} {item.free ? <span className="whitespace-nowrap">· {item.free}</span> : null}
              </span>
            </span>
            <button type="button" className={OUTLINE_BUTTON} onClick={() => onPick(item.step)} aria-label={`Review ${item.title.toLowerCase()}`}>
              Review…
            </button>
          </li>
        ))}
      </ul>
      <p className="pb-1 text-[12.5px] text-[var(--ink-2)]">Nothing is removed until you confirm, and Yard never touches its own containers, images and network, or anything that belongs to one of your apps.</p>
    </Dialog>
  );
}

function List({ prunable }: { prunable: Prunable }) {
  return (
    <>
      <ul className="mt-2 max-h-56 overflow-y-auto rounded-[var(--radius-tree)] border border-[var(--line)] text-[13px]" aria-label="What will be removed">
        {prunable.items.map((item) => (
          <li key={item.id} className="flex items-baseline gap-3 border-t border-[var(--line)] px-3 py-1.5 first:border-t-0">
            <span className="min-w-0 flex-1 break-all font-mono text-[12px]">{item.name}</span>
            <span className="flex-shrink-0 whitespace-nowrap text-[12px] tabular-nums text-[var(--ink-2)]">{item.size > 0 ? formatBytes(item.size) : item.detail}</span>
          </li>
        ))}
      </ul>
      {prunable.kept.length > 0 ? (
        <details className="mt-2 text-[12.5px] text-[var(--ink-2)]">
          <summary className="cursor-pointer">Kept: {plural(prunable.kept.length, 'item')}</summary>
          <ul className="mt-1 flex flex-col gap-1">
            {prunable.kept.map((k) => (
              <li key={k.name}>
                <span className="font-mono">{k.name}</span>: {k.reason}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </>
  );
}

/** Reads the preview; `again` changes when it should be read anew (the images toggle). */
function usePreview(kind: PruneKind, dangling: boolean): { prunable: Prunable | null; error: string | null } {
  const [state, setState] = useState<{ key: string; prunable: Prunable | null; error: string | null }>({ key: '', prunable: null, error: null });
  const key = `${kind}:${dangling}`;
  useEffect(() => {
    let live = true;
    getPrunable(kind, { dangling }).then(
      (prunable) => live && setState({ key, prunable, error: null }),
      (error: unknown) => live && setState({ key, prunable: null, error: requestErrorMessage(error, 'Yard could not read what can be removed.') }),
    );
    return () => {
      live = false;
    };
  }, [kind, dangling, key]);
  return state.key === key ? state : { prunable: null, error: null };
}

/** What a prune did, in words. */
export function ResultDialog({ title, result, onClose }: { title: string; result: PruneResult; onClose: () => void }) {
  const crates = cratesFor(result);
  return (
    <Dialog title={title} onClose={onClose} footer={<button type="button" className={OUTLINE_BUTTON} onClick={onClose}>Done</button>}>
      <div className="flex flex-col gap-2 pb-1 text-[13.5px]" data-testid="prune-result">
        {crates > 0 ? <CleanupPicture crates={crates} /> : null}
        <p role="status">
          {result.removed.length === 0 && result.skipped.length === 0
            ? result.freed > 0
              ? `Freed ${formatBytes(result.freed)}.`
              : 'Nothing needed removing.'
            : `Removed ${plural(result.removed.length, 'item')}${result.freed > 0 ? `, freed ${formatBytes(result.freed)}` : ''}.`}
        </p>
        {result.skipped.length > 0 ? (
          <div>
            <p className="font-medium" style={{ color: 'var(--hue-orange-ink)' }}>
              {plural(result.skipped.length, 'item')} could not be removed:
            </p>
            <ul className="mt-1 flex flex-col gap-1 text-[12.5px]">
              {result.skipped.map((s) => (
                <li key={s.name}>
                  <span className="break-all font-mono">{s.name}</span>: {s.reason}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>
    </Dialog>
  );
}

interface FlowProps {
  onClose: () => void;
  /** After something was removed, so the lists are read again. */
  onDone: () => void;
}

const TITLES: Record<PruneKind, string> = { containers: 'Remove stopped containers', images: 'Remove unused images', volumes: 'Remove unused volumes', networks: 'Remove unused networks' };
const LABELS: Record<PruneKind, string> = { containers: 'Remove containers', images: 'Remove images', volumes: 'Remove volumes', networks: 'Remove networks' };

/** Review, confirm and result for containers, images, volumes and networks. */
export function PruneFlow({ kind, onClose, onDone }: FlowProps & { kind: PruneKind }) {
  const [everything, setEverything] = useState(false);
  const [result, setResult] = useState<PruneResult | null>(null);
  const { prunable, error } = usePreview(kind, kind === 'images' ? !everything : true);

  if (result) {
    return (
      <ResultDialog
        title={TITLES[kind]}
        result={result}
        onClose={() => {
          onDone();
          onClose();
        }}
      />
    );
  }

  const run = async (typed: string): Promise<string | null> => {
    if (!prunable) return 'Wait for the list to load.';
    try {
      let outcome: PruneResult;
      if (kind === 'volumes') {
        const { token } = await confirmVolumePrune(typed);
        outcome = await pruneVolumes(prunable.items.map((i) => i.name), token);
      } else if (kind === 'containers') outcome = await pruneContainers();
      else if (kind === 'images') outcome = await pruneImages(!everything);
      else outcome = await pruneNetworks();
      setResult(outcome);
      return null;
    } catch (e) {
      return requestErrorMessage(e, 'Yard could not clean up.');
    }
  };

  const none = prunable?.items.length === 0;
  let body: ReactNode;
  if (error) body = <p role="alert" style={{ color: 'var(--hue-red-ink)' }}>{error}</p>;
  else if (!prunable) body = <p className="text-[var(--ink-2)]">Reading what can be removed…</p>;
  else if (none) body = <p>Nothing to remove here.</p>;
  else {
    body = (
      <>
        <p>
          {plural(prunable.items.length, 'item')} will be removed{prunable.size > 0 ? `, about ${formatBytes(prunable.size)}` : ''}.{' '}
          {kind === 'volumes' ? 'Their data is deleted for good. No container uses them and no app owns them, so no backup job covers them.' : kind === 'containers' ? 'Anything they wrote inside themselves is deleted; volumes stay.' : kind === 'images' ? 'Pulling an image again needs the registry.' : 'Nothing is lost.'}
        </p>
        <List prunable={prunable} />
      </>
    );
  }

  return (
    <ConfirmDialog
      title={TITLES[kind]}
      actionLabel={LABELS[kind]}
      word={kind === 'volumes' ? PHRASE : undefined}
      disabled={!prunable || none}
      keepOpen
      onConfirm={run}
      onClose={onClose}
    >
      {kind === 'images' ? (
        <label className="mb-2 flex items-center gap-2 text-[13px]">
          <input type="checkbox" checked={everything} onChange={(e) => setEverything(e.target.checked)} />
          Also remove unused images that have a name (not only untagged ones)
        </label>
      ) : null}
      {body}
    </ConfirmDialog>
  );
}

/** Clearing the build cache: one confirmation, then the freed space. */
export function BuildCacheFlow({ reclaimable, onClose, onDone }: FlowProps & { reclaimable: number }) {
  const [freed, setFreed] = useState<number | null>(null);
  if (freed !== null) {
    return (
      <ResultDialog
        title="Clear build cache"
        result={{ removed: [], skipped: [], freed }}
        onClose={() => {
          onDone();
          onClose();
        }}
      />
    );
  }
  return (
    <ConfirmDialog
      title="Clear build cache"
      actionLabel="Clear build cache"
      busyLabel="Clearing…"
      keepOpen
      onClose={onClose}
      onConfirm={async () => {
        try {
          const { freed: bytes } = await pruneBuildCache();
          onDone(); // the totals behind the dialog are read again now, not only after "Done"
          setFreed(bytes ?? 0);
          return null;
        } catch (e) {
          return requestErrorMessage(e, 'Yard could not clear the build cache.');
        }
      }}
    >
      <p>
        This deletes the layers image builds left behind{reclaimable > 0 ? ` (about ${formatBytes(reclaimable)})` : ''}. Nothing that runs depends on them; the next build may take longer.
      </p>
    </ConfirmDialog>
  );
}
