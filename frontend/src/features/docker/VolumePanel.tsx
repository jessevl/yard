/**
 * @file VolumePanel.tsx
 * @description A volume's side panel: name, driver, size, where it lives on disk, who uses it (containers and apps, as links), and whether a backup job covers the app that uses it. Remove is here and opens the typed confirmation; when the volume is in use or an app owns it, the button is off and the reason is in words.
 * Used by: DockerPage, through the stage's side panel slot.
 */
import { getVolumeDetail, type Coverage, type DockerVolumeRow } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';
import { Box, Clock, Database, Folder, Shield, Trash2 } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { AppLinks, BlockedNote, DockerLink, Tag } from './dockerParts';
import { useDetail } from './useDetail';
import { BACKUP_TEXT, volumeBackup, volumeName } from './dockerText';

export function VolumePanel({ row, coverage, onRemove }: { row: DockerVolumeRow; coverage: Coverage | null; onRemove: () => void }) {
  const { data: d, error } = useDetail(row.name, () => getVolumeDetail(row.name), row.containers.length);
  const backup = volumeBackup(row.apps, coverage);

  return (
    <div className="flex flex-col gap-3.5 p-[18px] [--icon-bg:var(--paper-2)]" data-testid="volume-panel">
      <div className="flex flex-wrap items-center gap-2">
        <Tag>{row.inUse ? 'In use' : 'Unused'}</Tag>
        {row.anonymous ? <Tag>Anonymous</Tag> : null}
      </div>
      <div className="flex flex-col gap-2">
        <button type="button" className={`${OUTLINE_BUTTON} w-full`} disabled={!row.removable} onClick={onRemove} aria-describedby={row.removable ? undefined : 'volume-blocked'}>
          <Trash2 className="h-4 w-4" aria-hidden="true" />
          Remove volume…
        </button>
        {!row.removable ? (
          <div id="volume-blocked">
            <BlockedNote blocked={row.blocked} />
          </div>
        ) : (
          <PanelNote>Removing a volume deletes its data for good. You will be asked to type its name.</PanelNote>
        )}
      </div>
      {error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}

      <PanelSection title="Details">
        <Property icon={Database} label="Size">
          {row.size >= 0 ? formatBytes(row.size) : 'Not measured'}
        </Property>
        <Property icon={Box} label="Driver">
          {row.driver}
        </Property>
        <Property icon={Clock} label="Created">
          {formatDateTime(row.created)}
        </Property>
        <Property icon={Folder} label="On disk">
          <span className="truncate font-mono text-[12px]" title={row.mountpoint}>
            {row.mountpoint}
          </span>
        </Property>
        {d?.project ? (
          <Property icon={Folder} label="Project">
            <span className="truncate font-mono text-[12px]">{d.project}</span>
          </Property>
        ) : null}
      </PanelSection>

      <PanelSection title="Used by">
        {row.apps.length > 0 ? (
          <Property icon={Folder} label="Apps">
            <AppLinks slugs={row.apps} />
          </Property>
        ) : null}
        {row.containers.length === 0 ? (
          <PanelNote>No container uses this volume.</PanelNote>
        ) : d ? (
          d.usedBy.map((c) => (
            <Property key={c.id} icon={Box} label={c.state}>
              <DockerLink kind="containers" to={c.id}>{c.name}</DockerLink>
            </Property>
          ))
        ) : (
          <PanelNote>{row.containers.join(', ')}</PanelNote>
        )}
      </PanelSection>

      <PanelSection title="Backups">
        <Property icon={Shield} label="Backed up">
          <span>{backup === 'covered' ? 'Yes' : backup === 'partly' ? 'Partly' : 'No'}</span>
        </Property>
        <PanelNote>{coverage ? BACKUP_TEXT[backup] : 'Reading the backup jobs…'}</PanelNote>
      </PanelSection>
      <p className="sr-only">{volumeName(row)}</p>
    </div>
  );
}
