/**
 * @file RemoveDialogs.tsx
 * @description The confirmations for removing one container, image, volume or network. Each names exactly what is lost and what stays. A volume is data: its dialog shows whether a backup job covers it, asks for the volume's name, and does the two steps the server wants (the typed word returns a one-time token, then the DELETE spends it).
 * Used by: DockerPage.
 */
import { confirmVolumeRemoval, removeContainer, removeImage, removeNetwork, removeVolume, requestErrorMessage, type Coverage, type DockerContainerRow, type DockerImageRow, type DockerNetworkRow, type DockerVolumeRow } from '@/api';
import { formatBytes } from '@/lib/format';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { BACKUP_TEXT, imageName, volumeBackup, volumeName } from './dockerText';

interface Props<T> {
  row: T;
  onClose: () => void;
  /** Called after the removal worked, so the list is read again and the panel closes. */
  onDone: () => void;
}

async function attempt(work: () => Promise<unknown>, done: () => void, fallback: string): Promise<string | null> {
  try {
    await work();
    done();
    return null;
  } catch (error) {
    return requestErrorMessage(error, fallback);
  }
}

export function RemoveContainerDialog({ row, onClose, onDone }: Props<DockerContainerRow>) {
  return (
    <ConfirmDialog title={`Remove ${row.name}`} actionLabel="Remove container" onClose={onClose} onConfirm={() => attempt(() => removeContainer(row.id), onDone, 'Yard could not remove the container.')}>
      <p>
        This deletes the stopped container <strong>{row.name}</strong> and anything it wrote inside itself that is not in a volume or folder. Its image and its volumes stay, and so does anything in a folder it used.
      </p>
      <p className="mt-2">A container cannot be brought back; the image can start a new one.</p>
    </ConfirmDialog>
  );
}

export function RemoveImageDialog({ row, onClose, onDone }: Props<DockerImageRow>) {
  return (
    <ConfirmDialog title={`Remove ${imageName(row)}`} actionLabel="Remove image" onClose={onClose} onConfirm={() => attempt(() => removeImage(row.id), onDone, 'Yard could not remove the image.')}>
      <p>
        This deletes {row.tags.length > 1 ? `all ${row.tags.length} names of this image` : 'this image'} ({formatBytes(row.size)}) from the server. No container uses it. Pulling it again needs the internet and the registry.
      </p>
      {row.rollbackFor.length > 0 ? (
        <p className="mt-2 font-medium" style={{ color: 'var(--hue-orange-ink)' }}>
          The latest update of {row.rollbackFor.join(', ')} can be rolled back to this image. Once it is gone, that app can no longer go back.
        </p>
      ) : null}
    </ConfirmDialog>
  );
}

export function RemoveVolumeDialog({ row, coverage, onClose, onDone }: Props<DockerVolumeRow> & { coverage: Coverage | null }) {
  const backup = volumeBackup(row.apps, coverage);
  return (
    <ConfirmDialog
      title={`Remove ${volumeName(row)}`}
      word={row.name}
      actionLabel="Remove volume"
      onClose={onClose}
      onConfirm={(typed) =>
        attempt(
          async () => {
            const { token } = await confirmVolumeRemoval(row.name, typed);
            await removeVolume(row.name, token);
          },
          onDone,
          'Yard could not remove the volume.',
        )
      }
    >
      <p>
        This deletes the volume <strong className="break-all">{row.name}</strong>
        {row.size >= 0 ? ` and its ${formatBytes(row.size)} of data` : ' and its data'} for good.
      </p>
      <p className="mt-2" data-testid="volume-backup-note">
        <strong>{backup === 'covered' ? 'Backed up: yes.' : backup === 'partly' ? 'Backed up: partly.' : 'Backed up: no.'}</strong> {coverage ? BACKUP_TEXT[backup] : 'Yard could not read the backup jobs, so assume it is not backed up.'}
      </p>
    </ConfirmDialog>
  );
}

export function RemoveNetworkDialog({ row, onClose, onDone }: Props<DockerNetworkRow>) {
  return (
    <ConfirmDialog title={`Remove ${row.name}`} actionLabel="Remove network" onClose={onClose} onConfirm={() => attempt(() => removeNetwork(row.id), onDone, 'Yard could not remove the network.')}>
      <p>
        This removes the network <strong>{row.name}</strong>
        {row.subnet ? ` (${row.subnet})` : ''}. No container is connected to it. Nothing is lost; an app that needs a network like this one makes it again when it starts.
      </p>
    </ConfirmDialog>
  );
}
