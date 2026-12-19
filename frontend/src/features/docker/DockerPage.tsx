/**
 * @file DockerPage.tsx
 * @description The Docker pages (under Docker in the Apps pane): every container (Yard's own included), image, volume and network, with Docker's disk use at the top. Each row opens a side panel with its details and actions (`?open=<id>` keeps the selection, so other pages can link here); the Clean up menu removes what is unused, with a review and a confirmation each. Search and filter chips narrow the list; on a phone the rows stack as cards and the panel is a full-screen sheet.
 * Used by: the /docker/* routes.
 */
import { useEffect, useState, type ReactNode } from 'react';
import { getCoverage, type Coverage, type DockerKind } from '@/api';
import { formatBytes } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { useDockerStore } from '@/stores/dockerStore';
import { Segmented, OUTLINE_BUTTON } from '@/ui/controls';
import { INPUT_CLASS } from '@/ui/fields';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { BuildCacheFlow, CleanUpMenu, PruneFlow, type CleanUpStep } from './CleanUp';
import { ContainerPanel } from './ContainerPanel';
import { DockerList, type Ask } from './DockerLists';
import { DockerShell } from './DockerShell';
import { ImagePanel } from './ImagePanel';
import { NetworkPanel } from './NetworkPanel';
import { RemoveContainerDialog, RemoveImageDialog, RemoveNetworkDialog, RemoveVolumeDialog } from './RemoveDialogs';
import { VolumePanel } from './VolumePanel';
import {
  filterContainers, filterImages, filterNetworks, filterVolumes, findContainer, findImage, findNetwork, findVolume, imageName, plural, volumeName, type Filter,
} from './dockerText';

const TITLES: Record<DockerKind, string> = { containers: 'Containers', images: 'Images', volumes: 'Docker storage', networks: 'Networks' };

const CHIPS: Record<DockerKind, readonly { value: Filter; label: string }[]> = {
  containers: [{ value: 'all', label: 'All' }, { value: 'running', label: 'Running' }, { value: 'stopped', label: 'Stopped' }],
  images: [{ value: 'all', label: 'All' }, { value: 'inUse', label: 'In use' }, { value: 'unused', label: 'Unused' }, { value: 'dangling', label: 'Dangling' }],
  volumes: [{ value: 'all', label: 'All' }, { value: 'inUse', label: 'In use' }, { value: 'unused', label: 'Unused' }],
  networks: [{ value: 'all', label: 'All' }, { value: 'inUse', label: 'In use' }, { value: 'unused', label: 'Unused' }],
};

const TOTALS_CLASS = 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(170px,1fr))] md:min-h-[150px]';

function Totals({ onClearCache }: { onClearCache: () => void }) {
  const df = useDockerStore((s) => s.df);
  // Until Docker's disk use arrives the tiles stand as empty outlines of the same size, so the search and the list below do not jump when the numbers land.
  if (!df) {
    return (
      <section aria-hidden="true" className={TOTALS_CLASS}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)]" />
        ))}
      </section>
    );
  }
  const parts = [
    { label: 'Images', row: df.images },
    { label: 'Containers', row: df.containers },
    { label: 'App data', row: df.volumes },
    { label: 'Build cache', row: df.buildCache },
  ];
  return (
    <section aria-label="Docker disk use" className={TOTALS_CLASS}>
      {parts.map(({ label, row }) => (
        <div key={label} className="flex flex-col gap-1 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
          <span className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{label}</span>
          <span className="text-[22px] font-[650] tabular-nums tracking-[-0.02em] text-[var(--ink)]">{formatBytes(row.size)}</span>
          <span className="text-[12.5px] text-[var(--ink-2)]">
            {row.count} · {row.active} in use{row.reclaimable > 0 ? ` · ${formatBytes(row.reclaimable)} reclaimable` : ''}
          </span>
          {label === 'Build cache' && row.reclaimable > 0 ? (
            <button type="button" className={`${OUTLINE_BUTTON} mt-1 self-start`} onClick={onClearCache}>
              Clear build cache…
            </button>
          ) : null}
        </div>
      ))}
    </section>
  );
}

function summary(kind: DockerKind, pages: ReturnType<typeof useDockerStore.getState>['pages']): string {
  if (kind === 'containers' && pages.containers) {
    const c = pages.containers.counts;
    return `${c.total} containers · ${c.running} running${c.restarting ? ` · ${c.restarting} restarting` : ''} · ${c.stopped} stopped`;
  }
  if (kind === 'images' && pages.images) {
    const c = pages.images.counts;
    return `${c.total} images · ${formatBytes(c.size)} · ${c.unused} unused, ${c.dangling} dangling · ${formatBytes(c.reclaimable)} could be freed`;
  }
  if (kind === 'volumes' && pages.volumes) {
    const c = pages.volumes.counts;
    return `${c.total} in Docker · ${formatBytes(c.size)} · ${c.unused} unused · ${formatBytes(c.reclaimable)} could be freed`;
  }
  if (kind === 'networks' && pages.networks) {
    const c = pages.networks.counts;
    return `${c.total} networks · ${c.inUse} in use · ${c.unused} unused`;
  }
  return 'Reading from Docker…';
}

function KindPage({ kind, children }: { kind: DockerKind; children?: ReactNode }) {
  const pages = useDockerStore((s) => s.pages);
  const error = useDockerStore((s) => s.errors[kind] ?? s.errors.df);
  const df = useDockerStore((s) => s.df);
  const mobile = useIsMobile();
  const { id, select, clear } = useSelectedRow();
  const [filter, setFilter] = useState<Filter>('all');
  const [search, setSearch] = useState('');
  const [ask, setAsk] = useState<Ask | null>(null);
  const [step, setStep] = useState<CleanUpStep | 'menu' | null>(null);
  const [coverage, setCoverage] = useState<Coverage | null>(null);

  useEffect(() => {
    void useDockerStore.getState().load(kind);
    void useDockerStore.getState().loadDF();
  }, [kind]);
  useEffect(() => {
    if (kind !== 'volumes') return;
    let live = true;
    getCoverage().then(
      (c) => live && setCoverage(c),
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [kind]);

  const containers = pages.containers?.containers ?? [];
  const images = pages.images?.images ?? [];
  const volumes = pages.volumes?.volumes ?? [];
  const networks = pages.networks?.networks ?? [];
  const loaded = Boolean(pages[kind]);

  const shown = {
    containers: filterContainers(containers, filter, search),
    images: filterImages(images, filter, search),
    volumes: filterVolumes(volumes, filter, search),
    networks: filterNetworks(networks, filter, search),
  };
  const count = shown[kind].length;

  const currentContainer = kind === 'containers' ? findContainer(containers, id) : undefined;
  const currentImage = kind === 'images' ? findImage(images, id) : undefined;
  const currentVolume = kind === 'volumes' ? findVolume(volumes, id) : undefined;
  const currentNetwork = kind === 'networks' ? findNetwork(networks, id) : undefined;
  const selectedKey = currentContainer?.id ?? currentImage?.id ?? currentVolume?.name ?? currentNetwork?.id ?? null;

  const done = () => {
    setAsk(null);
    clear();
    void useDockerStore.getState().refresh(kind);
  };
  const refreshAll = () => {
    void useDockerStore.getState().refresh(kind);
    if (kind !== 'containers') void useDockerStore.getState().load('containers');
  };

  return (
    <Page testId={`docker-${kind}`}>
      <PageHeader
        title={TITLES[kind]}
        sub={summary(kind, pages)}
        actions={
          <button type="button" className={OUTLINE_BUTTON} onClick={() => setStep('menu')}>
            Clean up…
          </button>
        }
      />
      <ErrorLine message={error} />
      <Totals onClearCache={() => setStep('buildCache')} />

      <div className="flex flex-wrap items-center gap-2.5" role="search">
        <input
          type="search"
          aria-label={`Search ${TITLES[kind].toLowerCase()}`}
          placeholder={`Search ${TITLES[kind].toLowerCase()}`}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className={`${INPUT_CLASS} max-w-xs flex-1`}
        />
        <Segmented options={CHIPS[kind]} value={filter} onChange={setFilter} label={`Show ${TITLES[kind].toLowerCase()}`} />
        {search || filter !== 'all' ? <span className="text-[12.5px] text-[var(--ink-2)]">{plural(count, kind.slice(0, -1))} shown</span> : null}
      </div>

      {loaded && count === 0 ? (
        <EmptyState kind="search" size="compact">
          {search || filter !== 'all' ? `No ${kind} match.` : `Docker has no ${kind} on this server.`}
        </EmptyState>
      ) : (
        <DockerList kind={kind} containers={shown.containers} images={shown.images} volumes={shown.volumes} networks={shown.networks} selected={selectedKey} open={select} ask={setAsk} mobile={mobile} />
      )}
      {children}

      {currentContainer ? (
        <PanelContent title={currentContainer.name}>
          <ContainerPanel row={currentContainer} onShell={() => setAsk({ type: 'shell', row: currentContainer })} onRemove={() => setAsk({ type: 'remove-container', row: currentContainer })} />
        </PanelContent>
      ) : null}
      {currentImage ? (
        <PanelContent title={imageName(currentImage)}>
          <ImagePanel row={currentImage} onRemove={() => setAsk({ type: 'remove-image', row: currentImage })} />
        </PanelContent>
      ) : null}
      {currentVolume ? (
        <PanelContent title={volumeName(currentVolume)}>
          <VolumePanel row={currentVolume} coverage={coverage} onRemove={() => setAsk({ type: 'remove-volume', row: currentVolume })} />
        </PanelContent>
      ) : null}
      {currentNetwork ? (
        <PanelContent title={currentNetwork.name}>
          <NetworkPanel row={currentNetwork} onRemove={() => setAsk({ type: 'remove-network', row: currentNetwork })} />
        </PanelContent>
      ) : null}

      {ask?.type === 'shell' ? <DockerShell row={ask.row} onClose={() => setAsk(null)} /> : null}
      {ask?.type === 'remove-container' ? <RemoveContainerDialog row={ask.row} onClose={() => setAsk(null)} onDone={done} /> : null}
      {ask?.type === 'remove-image' ? <RemoveImageDialog row={ask.row} onClose={() => setAsk(null)} onDone={done} /> : null}
      {ask?.type === 'remove-volume' ? <RemoveVolumeDialog row={ask.row} coverage={coverage} onClose={() => setAsk(null)} onDone={done} /> : null}
      {ask?.type === 'remove-network' ? <RemoveNetworkDialog row={ask.row} onClose={() => setAsk(null)} onDone={done} /> : null}

      {step === 'menu' ? <CleanUpMenu df={df} onPick={setStep} onClose={() => setStep(null)} /> : null}
      {step === 'buildCache' ? <BuildCacheFlow reclaimable={df?.buildCache.reclaimable ?? 0} onClose={() => setStep(null)} onDone={refreshAll} /> : null}
      {step && step !== 'menu' && step !== 'buildCache' ? <PruneFlow kind={step} onClose={() => setStep(null)} onDone={refreshAll} /> : null}
    </Page>
  );
}

/** The key resets the search and the chip when the person moves to another Docker page. */
export function DockerPage({ kind, children }: { kind: DockerKind; children?: ReactNode }) {
  return (
    <KindPage key={kind} kind={kind}>
      {children}
    </KindPage>
  );
}
