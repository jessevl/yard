/**
 * @file ContainerParts.tsx
 * @description What the containers table of an app can do: the "…" menu of a container row (details, start or restart and stop, recreate, shell, logs of that service, full inspect on the Docker page) and a compact summary dialog (state, image, health, restarts, how it last ended, ports, folders and volumes, networks) that links to the full inspect view at /docker/containers?open=<id>.
 * Used by: AppOverviewTab.
 */
import { useRouter } from '@tanstack/react-router';
import type { Container, ContainerAction } from '@/api';
import { formatBytes } from '@/lib/format';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { PanelSection, Property } from '@/ui/Property';
import { RowMenu, type RowMenuItem } from '@/ui/RowMenu';
import { containerStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { Box, Database, Folder, Globe, RotateCcw } from '@/icons/chrome';
import { doingText, endedText, runOnContainer } from './containerActions';

interface MenuProps {
  slug: string;
  container: Container;
  managed: boolean;
  onDetails: () => void;
  onShell: () => void;
  onLogs: () => void;
  onNotice: (text: string | null, problem?: boolean) => void;
}

export function ContainerMenu({ slug, container, managed, onDetails, onShell, onLogs, onNotice }: MenuProps) {
  const router = useRouter();
  const act = (action: ContainerAction) => () => {
    onNotice(doingText(action, container));
    void runOnContainer(slug, container, action).then((problem) => onNotice(problem, Boolean(problem)));
  };
  const name = container.service || container.name;
  const items: RowMenuItem[] = [{ label: 'Details', onSelect: onDetails }];
  if (container.state === 'running') items.push({ label: 'Restart', onSelect: act('restart') }, { label: 'Stop', onSelect: act('stop') });
  else items.push({ label: 'Start', onSelect: act('start') });
  if (managed) items.push({ label: 'Recreate', onSelect: act('recreate') });
  items.push(
    { label: 'Shell', disabled: container.state !== 'running', onSelect: onShell },
    { label: 'Logs', onSelect: onLogs },
    { label: 'Docker details', onSelect: () => router.history.push(`/docker/containers?open=${encodeURIComponent(container.id)}`) },
  );
  return <RowMenu label={`${name} actions`} items={items} />;
}

export function ContainerDialog({ container, onClose }: { container: Container; onClose: () => void }) {
  const router = useRouter();
  const name = container.service || container.name;
  const mounts = (container.mounts ?? []).filter((m) => m.type === 'bind' || m.type === 'volume');
  return (
    <Dialog
      title={name}
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            className={OUTLINE_BUTTON}
            onClick={() => {
              onClose();
              router.history.push(`/docker/containers?open=${encodeURIComponent(container.id)}`);
            }}
          >
            Full details in Docker
          </button>
          <button type="button" className={OUTLINE_BUTTON} data-autofocus onClick={onClose}>
            Close
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3.5 pb-2 pt-1" data-testid="container-summary">
        <div className="flex flex-wrap items-center gap-2">
          <StatusChip status={containerStatus(container)} />
          <span className="text-[13px] text-[var(--ink-2)]">{endedText(container)}</span>
        </div>
        <PanelSection title="Container">
          <Property icon={Box} label="Image">
            <span className="truncate font-mono text-[12px]" title={container.image}>
              {container.image}
            </span>
          </Property>
          <Property icon={RotateCcw} label="Restarts">
            {container.restartCount}
          </Property>
          {container.memLimit ? (
            <Property icon={Database} label="Memory limit">
              {formatBytes(container.memLimit)}
            </Property>
          ) : null}
          <Property icon={Globe} label="Networks">
            {(container.networks ?? []).join(', ') || '—'}
          </Property>
        </PanelSection>
        <PanelSection title="Ports">
          {container.ports.length === 0 ? (
            <span className="text-[12.5px] text-[var(--ink-2)]">No ports.</span>
          ) : (
            container.ports.map((p) => (
              <Property key={`${p.private}/${p.proto}`} icon={Globe} label={`${p.private}/${p.proto}`}>
                {p.public ? `published on ${p.public}` : 'internal'}
              </Property>
            ))
          )}
        </PanelSection>
        <PanelSection title="Data">
          {mounts.length === 0 ? (
            <span className="text-[12.5px] text-[var(--ink-2)]">No App data or Files.</span>
          ) : (
            mounts.map((m) => (
              <Property key={`${m.source}:${m.destination}`} icon={m.type === 'volume' ? Database : Folder} label={m.destination}>
                <span className="truncate font-mono text-[12px]" title={m.source}>
                  {m.type === 'volume' ? m.name || 'Docker storage' : m.source}
                  {m.rw ? '' : ' (read only)'}
                </span>
              </Property>
            ))
          )}
        </PanelSection>
      </div>
    </Dialog>
  );
}
