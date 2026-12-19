/**
 * @file MediaFolders.tsx
 * @description "Folders" in a media app's panel: the media folder each app that uses it keeps (name, folder, disk). When they are not all the same, a warning in words says imports become copies, with "Use one folder for both", which points the others at the folder Reel uses and recreates them; the job is followed here and the app is read again when it ends.
 * Used by: MediaSections.
 */
import { useEffect, useState } from 'react';
import { matchMediaFolders, requestErrorMessage, type MediaFolders as Folders } from '@/api';
import { AlertTriangle } from '@/icons/chrome';
import { useJob } from '@/lib/useJob';
import { useMediaStore } from '@/stores/mediaStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PanelNote } from '@/ui/Property';
import { JobSummary } from '../JobSummary';

export function MediaFolders({ id, folders }: { id: string; folders: Folders }) {
  const [jobId, setJobId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const over = job?.status === 'succeeded' || job?.status === 'failed' || job?.status === 'cancelled';
  useEffect(() => {
    if (over) void useMediaStore.getState().loadApp(id);
  }, [over, id]);

  const start = async () => {
    setError(null);
    try {
      setJobId(await matchMediaFolders());
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not start this.'));
    }
  };

  if (folders.uses.length === 0) return <PanelNote>No media folder is in use yet.</PanelNote>;
  return (
    <div className="flex flex-col gap-1.5" data-testid="media-folders">
      <ul className="flex flex-col gap-1 text-[13px]">
        {folders.uses.map((u) => (
          <li key={u.app} className="flex flex-wrap gap-x-2 text-[var(--ink)]">
            <b className="font-semibold">{u.name}</b>
            <code className="font-mono text-[12.5px] text-[var(--ink-2)]">{u.path}</code>
            {u.disk ? <span className="text-[var(--ink-2)]">on {u.disk}</span> : null}
          </li>
        ))}
      </ul>
      {folders.problem ? (
        <div role="alert" className="flex flex-col gap-2 rounded-[var(--radius-list)] px-3 py-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
          <p className="flex items-start gap-2.5">
            <AlertTriangle className="mt-0.5 h-[18px] w-[18px] flex-shrink-0" aria-hidden="true" />
            <span>{folders.problem}</span>
          </p>
          <div>
            <button type="button" className={OUTLINE_BUTTON} disabled={jobId !== null && !over} onClick={() => void start()}>
              Use one folder for both
            </button>
          </div>
        </div>
      ) : (
        <PanelNote>The apps share one folder, so a finished download moves into the library instantly.</PanelNote>
      )}
      {jobId ? <JobSummary job={job} doing="Pointing the apps at one folder" /> : null}
      <ErrorLine message={error} />
    </div>
  );
}
