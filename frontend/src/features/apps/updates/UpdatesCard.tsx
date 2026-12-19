/**
 * @file UpdatesCard.tsx
 * @description Updates on App detail's Overview: what the last check found per image (a newer build of the same tag, a newer version tag headlined "0.2.0 → 0.4.15", a newer major version with its own button, release notes link, or why an image is not checked), "Update now" with the update as a swap of containers above the job's progress and a plain account of how it ended (including a rollback), "Check now", and the update policy. Apps Yard has no record of cannot keep a policy, so the control says so instead of failing.
 * Used by: AppOverviewTab.
 */
import { useEffect, useRef } from 'react';
import { isFinished, type App, type ImageUpdate, type UpdatePolicy } from '@/api';
import { AlertTriangle, Check, ExternalLink, Loader2 } from '@/icons/chrome';
import { formatWhen } from '@/lib/format';
import { useJob } from '@/lib/useJob';
import { colourKeyOf } from '@/pictures/kit/palette';
import { SwapPicture } from '@/pictures/swap';
import { swapStage } from '@/pictures/swap/model';
import { useAppsStore } from '@/stores/appsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { Card, CardHeader } from '@/ui/Card';
import { CORAL_BUTTON, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import { MajorOffer } from './MajorOffer';
import { describeImage, jobOutcome, outcomeOf, POLICIES, policyText } from './updateText';

const LINK = 'inline-flex items-center gap-1 self-start rounded-sm text-[12.5px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

function ImageRow({ image, app, disabled }: { image: ImageUpdate; app: App; disabled: boolean }) {
  const found = describeImage(image);
  const icon = found.tone === 'ok' ? 'check' : found.tone === 'warn' ? 'alert' : found.tone === 'info' ? 'up' : 'dot';
  return (
    <li className="flex flex-col gap-1 border-t border-[var(--line)] py-2.5 first:border-t-0" data-testid={`update-image-${image.service}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-[12.5px] font-medium text-[var(--ink)]">{image.service}</span>
        <span className="min-w-0 truncate font-mono text-[12px] text-[var(--ink-2)]">{image.image}</span>
        <span className="flex-1" />
        <StatusChip status={{ tone: found.tone, icon, label: found.title }} />
      </div>
      <p className="text-[12.5px] text-[var(--ink-2)]">{found.detail}</p>
      {app.managed ? <MajorOffer image={image} name={app.name} disabled={disabled} onUpdate={() => void useUpdatesStore.getState().start(app.slug, true)} /> : null}
      {image.notes ? (
        <a className={LINK} href={image.notes} target="_blank" rel="noreferrer">
          What’s new
          <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
          <span className="sr-only">(new tab)</span>
        </a>
      ) : null}
    </li>
  );
}

/** The running or finished update (or rollback) of this app, with its outcome in words. */
export function RunNotice({ app }: { app: Pick<App, 'slug' | 'name'> }) {
  const run = useUpdatesStore((s) => s.runs[app.slug]);
  const history = useUpdatesStore((s) => s.history[app.slug]);
  const { job } = useJob(run?.jobId ?? null);
  const handled = useRef<string | null>(null);
  const finished = job ? isFinished(job) : false;
  const jobId = run?.jobId ?? null;
  const mobile = useIsMobile();
  const known = useAppsStore((s) => s.detail[app.slug] ?? s.list?.apps.find((a) => a.slug === app.slug));
  useEffect(() => {
    if (!jobId || !finished || handled.current === jobId) return;
    handled.current = jobId;
    void useUpdatesStore.getState().finishRun(app.slug);
  }, [jobId, finished, app.slug]);

  if (!run) return null;
  const record = history?.find((h) => h.jobId === run.jobId);
  const outcome = run.error
    ? { tone: 'bad' as const, title: 'Could not start', detail: run.error }
    : finished
      ? record
        ? outcomeOf(record.result, job?.error)
        : jobOutcome(run.kind, job?.status ?? '', job?.error ?? '')
      : null;
  const hue = outcome ? (outcome.tone === 'ok' ? 'green' : outcome.tone === 'warn' ? 'orange' : 'red') : 'blue';
  const doing = run.kind === 'update' ? `Updating ${app.name}` : `Rolling back ${app.name}`;

  return (
    <div role="status" aria-live="polite" className="flex flex-col gap-2 rounded-2xl p-3 text-[13px]" style={{ background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` }} data-testid="update-run">
      {run.error ? null : (
        <SwapPicture stage={swapStage(job, run.kind, record?.result)} colour={known ? colourKeyOf(known) : 'blue'} className={`w-full overflow-hidden rounded-xl ${mobile ? 'h-[140px]' : 'h-[170px]'}`} />
      )}
      {outcome ? (
        <div className="flex items-start gap-2">
          {outcome.tone === 'ok' ? <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" /> : <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />}
          <span>
            <b className="font-semibold">{outcome.title}.</b> {outcome.detail}
          </span>
        </div>
      ) : (
        <div className="flex items-start gap-2">
          <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 motion-safe:animate-spin" aria-hidden="true" />
          <span>
            {doing}
            {job?.message ? ` · ${job.message}` : '…'}
            {job && job.progress > 0 ? ` (${Math.round(job.progress)}%)` : ''}
          </span>
        </div>
      )}
      {outcome ? (
        <button type="button" className="self-start rounded-md text-[12.5px] font-medium underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => useUpdatesStore.getState().clearRun(app.slug)}>
          Dismiss
        </button>
      ) : null}
    </div>
  );
}

export function UpdatesCard({ app }: { app: App }) {
  const state = useUpdatesStore((s) => s.states[app.slug]);
  const run = useUpdatesStore((s) => s.runs[app.slug]);
  const checking = useUpdatesStore((s) => s.checking[app.slug]);
  const checkError = useUpdatesStore((s) => s.checkError[app.slug]);
  const { job } = useJob(run?.jobId ?? null);
  useEffect(() => {
    void useUpdatesStore.getState().loadState(app.slug);
  }, [app.slug]);

  const running = Boolean(run && !run.error && (!run.jobId || !job || !isFinished(job))) || app.state === 'updating';
  const available = state?.available ?? app.updateAvailable ?? false;
  const skipped = Boolean(state?.images.some((i) => i.skippedVersion));
  const policy = state?.policy ?? 'ask';
  const recorded = Boolean(app.source);
  const meta = !state ? 'Reading…' : state.checkedAt ? `Checked ${formatWhen(state.checkedAt)}` : 'Not checked yet';

  const skip = async (value: boolean) => {
    const error = await useUpdatesStore.getState().skip(app.slug, value);
    useUpdatesStore.setState((s) => ({ checkError: { ...s.checkError, [app.slug]: error ?? undefined } }));
  };

  const choose = (next: UpdatePolicy) => {
    if (!recorded) return;
    void useUpdatesStore.getState().setPolicy(app.slug, next).then((error) => {
      useUpdatesStore.setState((s) => ({ checkError: { ...s.checkError, [app.slug]: error ?? undefined } }));
    });
  };

  return (
    <Card label="Updates">
      <CardHeader title="Updates" meta={meta} />
      {state && state.images.length > 0 ? (
        <ul className="flex flex-col" aria-label="Images">
          {state.images.map((image) => (
            <ImageRow key={image.service} image={image} app={app} disabled={running} />
          ))}
        </ul>
      ) : (
        <p className="text-[13px] text-[var(--ink-2)]">{!state ? 'Reading the last check…' : state.checkedAt ? 'This app has no images to check.' : 'Yard has not checked this app yet. Press Check now, or wait for the daily check.'}</p>
      )}
      <RunNotice app={app} />
      <ErrorLine message={checkError ?? null} />
      <div className="flex flex-wrap items-center gap-2">
        {available && app.managed ? (
          <button type="button" className={CORAL_BUTTON} disabled={running} onClick={() => void useUpdatesStore.getState().start(app.slug)}>
            Update now
          </button>
        ) : null}
        {available && app.managed && recorded ? (
          <button type="button" className={OUTLINE_BUTTON} disabled={running} onClick={() => void skip(true)}>
            Skip this version
          </button>
        ) : null}
        {skipped && recorded ? (
          <button type="button" className={OUTLINE_BUTTON} disabled={running} onClick={() => void skip(false)}>
            Undo skip
          </button>
        ) : null}
        <button type="button" className={OUTLINE_BUTTON} disabled={Boolean(checking) || running} onClick={() => void useUpdatesStore.getState().check(app.slug)}>
          {checking ? 'Checking…' : 'Check now'}
        </button>
        {available && app.managed ? <span className="min-w-0 flex-[1_1_240px] text-[12.5px] text-[var(--ink-2)]">Pulls the new images (for a new version, Yard first changes the tag in the compose file), restarts the app and waits until it is healthy. If it is not, Yard goes back to the old images. “Skip this version” hides this update until a newer one comes out.</span> : null}
      </div>
      <div className="flex flex-col gap-1.5 border-t border-[var(--line)] pt-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[13px] font-medium text-[var(--ink)]">Update policy</span>
          <Segmented label="Update policy" value={policy} options={POLICIES.map((p) => ({ value: p.value, label: p.label }))} onChange={choose} />
        </div>
        <p className="text-[12.5px] text-[var(--ink-2)]" data-testid="policy-text">
          {recorded ? policyText(policy) : 'Yard keeps a policy only for apps it deployed or adopted. Adopt this app to choose one; until then it is always “Ask me”.'}
        </p>
      </div>
    </Card>
  );
}
