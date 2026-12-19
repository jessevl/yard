/**
 * @file NetworkPanel.tsx
 * @description A network's side panel: driver, subnet, gateway and flags, the containers on it with their addresses and the names they answer to (as links), and the apps. Remove is here; the engine's built-in networks and Yard's own are never removable, and a network with containers on it says which.
 * Used by: DockerPage, through the stage's side panel slot.
 */
import { getNetworkDetail, type DockerNetworkRow } from '@/api';
import { formatDateTime } from '@/lib/format';
import { Box, Clock, Folder, Globe, Lock, Trash2 } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { AppLinks, BlockedNote, DockerLink, Tag } from './dockerParts';
import { useDetail } from './useDetail';

export function NetworkPanel({ row, onRemove }: { row: DockerNetworkRow; onRemove: () => void }) {
  const { data: d, error } = useDetail(row.id, () => getNetworkDetail(row.id), row.containers.length);

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="network-panel">
      <div className="flex flex-wrap items-center gap-2">
        <Tag>{row.builtin ? 'Comes with Docker' : row.inUse ? 'In use' : 'Unused'}</Tag>
        {row.internal ? <Tag>Internal</Tag> : null}
      </div>
      <div className="flex flex-col gap-2">
        <button type="button" className={`${OUTLINE_BUTTON} w-full`} disabled={!row.removable} onClick={onRemove} aria-describedby={row.removable ? undefined : 'network-blocked'}>
          <Trash2 className="h-4 w-4" aria-hidden="true" />
          Remove network…
        </button>
        {!row.removable ? (
          <div id="network-blocked">
            <BlockedNote blocked={row.blocked} />
          </div>
        ) : null}
        {d?.managedBy ? <PanelNote>{`This is a network of the app ${d.managedBy}. Docker Compose makes it again the next time the app starts.`}</PanelNote> : null}
      </div>
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}

      <PanelSection title="Details">
        <Property icon={Box} label="Driver">
          {row.driver} · {row.scope}
        </Property>
        <Property icon={Globe} label="Subnet">
          <span className="font-mono text-[12px]">{row.subnet || '—'}</span>
        </Property>
        <Property icon={Globe} label="Gateway">
          <span className="font-mono text-[12px]">{row.gateway || '—'}</span>
        </Property>
        <Property icon={Lock} label="Outside access">
          {row.internal ? 'None (internal)' : 'Yes'}
        </Property>
        {d ? (
          <Property icon={Clock} label="Created">
            {formatDateTime(d.created)}
          </Property>
        ) : null}
        {row.apps.length > 0 ? (
          <Property icon={Folder} label="Apps">
            <AppLinks slugs={row.apps} />
          </Property>
        ) : null}
      </PanelSection>

      <PanelSection title="Containers">
        {row.containers.length === 0 ? (
          <PanelNote>No container is connected to this network.</PanelNote>
        ) : d ? (
          d.endpoints.map((c) => (
            <Property key={c.id} icon={Box} label={c.state === 'running' ? c.ipv4 || 'no address' : c.state}>
              <span className="flex min-w-0 flex-col items-end">
                <DockerLink kind="containers" to={c.id}>{c.name}</DockerLink>
                {c.aliases.length ? <span className="max-w-full truncate font-mono text-[11.5px] text-[var(--ink-2)]">{c.aliases.join(', ')}</span> : null}
              </span>
            </Property>
          ))
        ) : (
          <PanelNote>{row.containers.join(', ')}</PanelNote>
        )}
        <PanelNote>The names under a container are what other containers on this network reach it by.</PanelNote>
      </PanelSection>
    </div>
  );
}
