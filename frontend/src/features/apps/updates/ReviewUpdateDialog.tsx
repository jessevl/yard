/**
 * @file ReviewUpdateDialog.tsx
 * @description Update <app>: what an update changes before it starts. The header has the app's icon and where it stands now; the images that change are listed with now → new (those that stay say "Same"); the plan is four steps (Back up when a backup destination is set up, Download, Swap in, Check it is healthy, up to five minutes, and Yard goes back by itself when a container stays unhealthy) with Not now and Update now. After it starts the same dialog follows the job, in UpdateRunSteps, and closing it does not stop the update. The release notes links stay.
 * Used by: App detail's update banner and the Updates page.
 */
import { useEffect, useRef } from 'react';
import { isFinished, type App, type UpdateState } from '@/api';
import { ExternalLink } from '@/icons/chrome';
import { formatClock } from '@/lib/format';
import { useAppTopics } from '@/lib/useAppTopics';
import { useJob } from '@/lib/useJob';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { Step, Steps } from '@frameer/components/ui/Steps';
import { AppIcon, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { UpdateRunSteps } from './UpdateRunSteps';
import { MajorOffer } from './MajorOffer';
import { digestLine, majorOffer, policyText, updateHeadline } from './updateText';

const LINK = 'inline-flex items-center gap-1 rounded-sm text-[12.5px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';
const CAP = 'text-[12.5px] text-[var(--ink-2)]';


export function ReviewUpdateDialog({ slug, name, state, onClose }: { slug: string; name: string; state: UpdateState; onClose: () => void }) {
  const run = useUpdatesStore((s) => s.runs[slug]);
  const result = useUpdatesStore((s) => s.history[slug]?.find((entry) => entry.jobId === run?.jobId)?.result);
  const known: App | undefined = useAppsStore((s) => s.detail[slug] ?? s.list?.apps.find((a) => a.slug === slug));
  const destination = useBackupsStore((s) => s.overview?.destinations[0]);
  const { job } = useJob(run?.jobId ?? null);
  const handled = useRef<string | null>(null);
  useAppTopics([slug]);
  useEffect(() => {
    if (!useBackupsStore.getState().overview) void useBackupsStore.getState().load();
  }, []);

  const finished = job ? isFinished(job) : false;
  useEffect(() => {
    if (!run?.jobId || !finished || handled.current === run.jobId) return;
    handled.current = run.jobId;
    void useUpdatesStore.getState().finishRun(slug);
  }, [run?.jobId, finished, slug]);

  const changing = state.images.filter((i) => i.available);
  const same = state.images.filter((i) => !i.available);
  const majors = state.images.filter((i) => majorOffer(i));
  // One link: the first image that has release notes (the app's own, not its database's).
  const notes = [changing.map((i) => i.notes).find((n): n is string => Boolean(n))].filter((n): n is string => Boolean(n));
  const version = known?.version ?? '';
  const started = job?.started ? new Date(job.started.replace(' ', 'T')) : null;
  const sub = [version ? `now ${version}` : '', started && !Number.isNaN(started.getTime()) && run ? `started ${formatClock(started)}` : ''].filter(Boolean).join(' · ');
  // Closing a finished run clears it, so the next visit starts from the review again.
  const close = () => {
    if (run && (finished || run.error)) useUpdatesStore.getState().clearRun(slug);
    onClose();
  };
  let title = `Update ${name}`;
  if (run && !run.error && !finished) title = `Updating ${name}`;
  if (job?.status === 'succeeded') title = `Updated ${name}`;

  return (
    <Dialog
      title={title}
      onClose={close}
      size="2xl"
      footer={
        run ? (
          <>
            <span className={`${CAP} flex-1`}>{finished ? '' : 'Closing this does not stop the update.'}</span>
            <button type="button" className={OUTLINE_BUTTON} data-autofocus onClick={close}>
              Close
            </button>
          </>
        ) : (
          <>
            {changing.length > 0 && known?.source ? (
              <button type="button" className={`${OUTLINE_BUTTON} mr-auto`} onClick={() => void useUpdatesStore.getState().skip(slug, true).then((error) => (error ? useUpdatesStore.setState((st) => ({ checkError: { ...st.checkError, [slug]: error } })) : onClose()))}>
                Skip this version
              </button>
            ) : null}
            <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
              Not now
            </button>
            <button type="button" className={CORAL_BUTTON} disabled={changing.length === 0} onClick={() => void useUpdatesStore.getState().start(slug)}>
              Update now
            </button>
          </>
        )
      }
    >
      <div className="flex flex-col gap-4 pb-2 pt-1 text-[13.5px] text-[var(--ink)]" data-testid="review-update">
        <div className="flex items-center gap-3">
          <AppIcon initials={known?.icon.initials ?? name.slice(0, 2)} hue={known?.icon.hue ?? 'gray'} size="list" app={known ?? { slug }} />
          <div className="min-w-0 flex-1">
            <div className="text-[13.5px] text-[var(--ink-2)]">
              {sub}
              {notes.map((href, i) => (
                <span key={href}>
                  {sub || i > 0 ? ' · ' : ''}
                  <a className={LINK} href={href} target="_blank" rel="noreferrer">
                    What’s new
                    <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                    <span className="sr-only">(new tab)</span>
                  </a>
                </span>
              ))}
            </div>
          </div>
        </div>

        {run ? null : (
          <div role="table" aria-label="Images that change" className="overflow-hidden rounded-[var(--radius-list)] border border-[var(--line)]">
            {changing.length === 0 ? <p className="px-3 py-3 text-[13px] text-[var(--ink-2)]">{majors.length > 0 ? 'No update inside the current version.' : 'The last check found no newer image. Check for updates first.'}</p> : null}
            {changing.map((image, index) => {
              return (
                <div role="row" key={image.service} className={`grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 px-3 py-2.5 ${index ? 'border-t border-[var(--line)]' : ''}`} data-testid={`review-${image.service}`}>
                  <b role="cell" className="font-semibold">
                    {image.service}
                  </b>
                  <span role="cell" className="text-[13px] font-medium text-[var(--ink)]">
                    {updateHeadline(image)}
                  </span>
                  <span role="cell" className="col-span-2 min-w-0 text-[12.5px] text-[var(--ink-2)]">
                    <span className="block truncate font-mono text-[11.5px]">{image.image}</span>
                    {image.target ? <span className="block">Yard changes the tag in the compose file to {image.target}.</span> : null}
                    {image.current && image.latest ? (
                      <details>
                        <summary className="cursor-pointer text-[12px]">Details</summary>
                        <span className="block break-all font-mono text-[11px]">{digestLine(image)}</span>
                      </details>
                    ) : null}
                  </span>
                </div>
              );
            })}
            {same.map((image) => (
              <div role="row" key={image.service} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 border-t border-[var(--line)] px-3 py-2.5">
                <b role="cell" className="font-semibold">
                  {image.service}
                </b>
                <span role="cell">
                  <StatusWord tone="quiet">Same</StatusWord>
                </span>
                <span role="cell" className="col-span-2 truncate font-mono text-[11.5px] text-[var(--ink-2)]">
                  {image.image}
                </span>
              </div>
            ))}
          </div>
        )}

        {run
          ? null
          : majors.map((image) => <MajorOffer key={image.service} image={image} name={name} onUpdate={() => void useUpdatesStore.getState().start(slug, true)} />)}

        {run?.error ? <ErrorLine message={run.error} /> : null}
        {run && !run.error ? (
          <UpdateRunSteps slug={slug} name={name} version={version} job={job} result={result} destination={destination?.name ?? null} app={known} />
        ) : (
          <Steps label="What Yard does">
            {destination ? (
              <Step state="todo" title="Back up">
                <span className={CAP}>{name}’s data to {destination.name}. If that fails, nothing changes.</span>
              </Step>
            ) : null}
            <Step state="todo" title="Download">
              <span className={CAP}>
                {changing.length} {changing.length === 1 ? 'image' : 'images'} · {name} keeps running. The old images stay until the update works.
              </span>
            </Step>
            <Step state="todo" title="Swap in">
              <span className={CAP}>Only the containers whose image changed restart, in order, so {name} is down for a moment.</span>
            </Step>
            <Step state="todo" title="Check it is healthy">
              <span className={CAP}>Up to 5 minutes. If a container stays unhealthy, Yard tries to go back to {version || 'the old images'}{destination ? ' and restore the backup' : ''}.</span>
            </Step>
          </Steps>
        )}

        {run ? null : <p className={CAP}>{policyText(state.policy)}</p>}
      </div>
    </Dialog>
  );
}
