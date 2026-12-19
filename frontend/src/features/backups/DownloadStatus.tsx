/**
 * @file DownloadStatus.tsx
 * @description The line under Download. While Yard finds the file or folder in the backup it says so, with a
 * spinner and the time so far, because on cloud storage this can take a minute before the browser sees anything. Once
 * the browser has the link it names what is downloading and where to watch it: the browser's own downloads, which save
 * straight to disk and show the progress. A refusal is shown in words.
 * Used by: RestoreActions and NamesActions.
 */
import { useEffect, useState } from 'react';
import { Spinner } from '@frameer/components/ui/Spinner';
import { Download } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useDownloadStore } from '@/stores/downloadStore';
import { ErrorLine } from '@/ui/Page';

/** Whole seconds since `since` (a Date.now() value), ticking once a second; 0 without a start. */
function useSecondsSince(since: number | null): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (since === null) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [since]);
  return since === null ? 0 : Math.max(0, Math.floor((now - since) / 1000));
}

export function DownloadStatus() {
  const current = useDownloadStore((s) => s.current);
  const error = useDownloadStore((s) => s.error);
  const seconds = useSecondsSince(current?.phase === 'finding' ? current.since : null);
  // Leaving the restore point forgets the line.
  useEffect(() => () => useDownloadStore.getState().clear(), []);

  if (error) return <ErrorLine message={error} />;
  if (!current) return null;
  const line = 'flex items-start gap-2 text-[12.5px] text-[var(--ink)]';
  if (current.phase === 'finding') {
    return (
      <p role="status" className={line}>
        <Spinner size={16} />
        <span>
          Finding {current.name} in the backup{seconds >= 3 ? ` · ${seconds} s` : ''}. On cloud storage this can take a minute; the download starts by itself.
        </span>
      </p>
    );
  }
  return (
    <p role="status" className={line}>
      <Download className="mt-px h-4 w-4 shrink-0" aria-hidden="true" />
      <span>
        <b className="font-[650]">{current.name}</b>
        {current.size > 0 ? ` (${formatBytes(current.size)})` : ''} is downloading. Your browser’s downloads show how far it is
        {current.folder ? '; a folder is packed as it goes, so its size shows at the end' : ''}.
      </span>
    </p>
  );
}
