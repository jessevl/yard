/**
 * @file ImagePanel.tsx
 * @description An image's side panel: tags, id, size, age, where it comes from, who uses it (containers and apps, as links), what an app's rollback needs it for, its config (command, ports, environment) and how it was built. Remove is here, with the reason in words when Docker or Yard would refuse.
 * Used by: DockerPage, through the stage's side panel slot.
 */
import { getImageDetail, type DockerImageRow } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';
import { Box, Clock, Database, ExternalLink, Folder, Globe, RotateCcw, Trash2 } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { AppLinks, BlockedNote, DockerLink, LINK, Tag } from './dockerParts';
import { useDetail } from './useDetail';
import { imageName, shortId } from './dockerText';

export function ImagePanel({ row, onRemove }: { row: DockerImageRow; onRemove: () => void }) {
  const { data: d, error } = useDetail(row.id, () => getImageDetail(row.id), row.containers);
  const use = row.dangling ? 'Untagged' : row.inUse ? `Used by ${row.containers} ${row.containers === 1 ? 'container' : 'containers'}` : 'Unused';

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="image-panel">
      <div className="flex flex-wrap items-center gap-2">
        <Tag>{use}</Tag>
        <span className="min-w-0 truncate font-mono text-[12px] text-[var(--ink-2)]">{shortId(row.id)}</span>
      </div>
      <div className="flex flex-col gap-2">
        <button type="button" className={`${OUTLINE_BUTTON} w-full`} disabled={!row.removable} onClick={onRemove} aria-describedby={row.removable ? undefined : 'image-blocked'}>
          <Trash2 className="h-4 w-4" aria-hidden="true" />
          Remove image…
        </button>
        {!row.removable ? (
          <div id="image-blocked">
            <BlockedNote blocked={row.blocked} />
          </div>
        ) : null}
        {row.rollbackFor.length > 0 ? <PanelNote>{`The latest update of ${row.rollbackFor.join(', ')} can be rolled back to this image. Removing it ends that.`}</PanelNote> : null}
      </div>
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}

      <PanelSection title="Details">
        <Property icon={Box} label={row.tags.length > 1 ? 'Tags' : 'Tag'}>
          <span className="min-w-0 break-all font-mono text-[12px]">{row.tags.length ? row.tags.join(', ') : imageName(row)}</span>
        </Property>
        <Property icon={Database} label="Size">
          {formatBytes(row.size)}
        </Property>
        <Property icon={Clock} label="Created">
          {formatDateTime(row.created)}
        </Property>
        {d ? (
          <>
            <Property icon={Globe} label="Platform">
              {d.os}/{d.architecture}
            </Property>
            {d.registry ? (
              <Property icon={ExternalLink} label="From">
                {d.source ? (
                  <a href={d.source} target="_blank" rel="noreferrer" className={`${LINK} truncate`}>
                    {d.registry}
                  </a>
                ) : (
                  <span>{d.registry}</span>
                )}
              </Property>
            ) : null}
            <Property icon={Folder} label="Layers">
              {d.layers}
            </Property>
          </>
        ) : null}
      </PanelSection>

      <PanelSection title="Used by">
        {row.apps.length > 0 ? (
          <Property icon={Folder} label="Apps">
            <AppLinks slugs={row.apps} />
          </Property>
        ) : null}
        {d && d.usedBy.length > 0 ? (
          d.usedBy.map((c) => (
            <Property key={c.id} icon={Box} label={c.state}>
              <DockerLink kind="containers" to={c.id}>{c.name}</DockerLink>
            </Property>
          ))
        ) : (
          <PanelNote>{d || row.containers === 0 ? 'No container was created from this image.' : 'Reading…'}</PanelNote>
        )}
        {row.rollbackFor.length > 0 ? (
          <Property icon={RotateCcw} label="Rollback for">
            <AppLinks slugs={row.rollbackFor} />
          </Property>
        ) : null}
      </PanelSection>

      {d ? (
        <>
          <PanelSection title="Config">
            <PanelNote>
              <span className="break-all font-mono text-[12px]">{[...d.entrypoint, ...d.command].join(' ') || 'No default command'}</span>
            </PanelNote>
            {d.ports.length ? (
              <Property icon={Globe} label="Ports">
                <span className="font-mono text-[12px]">{d.ports.join(', ')}</span>
              </Property>
            ) : null}
            {d.env.length ? (
              <ul className="flex flex-col gap-1 text-[12px]" aria-label="Image environment">
                {d.env.map((v) => (
                  <li key={v.name} className="flex min-w-0 gap-2 font-mono">
                    <span className="flex-shrink-0 text-[var(--ink-2)]">{v.name}</span>
                    <span className="min-w-0 truncate">{v.masked && !v.value ? 'hidden' : v.value}</span>
                  </li>
                ))}
              </ul>
            ) : null}
          </PanelSection>
          {d.history.length ? (
            <PanelSection title="How it was built">
              <ol className="flex flex-col gap-1.5 text-[12px]" aria-label="Build steps, newest first">
                {d.history.map((h, i) => (
                  <li key={i} className="flex min-w-0 gap-2">
                    <span className="min-w-0 flex-1 break-all font-mono text-[var(--ink)]">{h.createdBy.replace(/^\/bin\/sh -c (#\(nop\) )?/, '').slice(0, 140)}</span>
                    <span className="flex-shrink-0 tabular-nums text-[var(--ink-2)]">{h.size > 0 ? formatBytes(h.size) : ''}</span>
                  </li>
                ))}
              </ol>
            </PanelSection>
          ) : null}
        </>
      ) : null}
    </div>
  );
}
