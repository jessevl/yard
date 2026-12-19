/**
 * @file updateText.ts
 * @description The words of updates and History: what an image's check found, what each policy does, how a run ended and who started it. Pure functions, so the plain-language outcomes (especially a rollback) are tested.
 * Used by: the updates card, the History tab and the rollback dialog.
 */
import type { HistoryRun, ImageUpdate, RunImage, RunResult, UpdatePolicy } from '@/api';
import type { Status } from '@/ui/status';

/** `sha256:3f2a…` as the first 12 characters of the hash. */
export function shortDigest(digest: string | undefined): string {
  if (!digest) return '';
  return digest.replace(/^sha256:/, '').slice(0, 12);
}

/** The tag of an image reference, or `latest` when it has none; empty for a digest reference. */
export function imageTag(reference: string): string {
  if (reference.includes('@')) return '';
  const slash = reference.lastIndexOf('/');
  const colon = reference.lastIndexOf(':');
  return colon > slash ? reference.slice(colon + 1) : 'latest';
}

/** The version a tag spells, "2.4.1" for `app:2.4.1` or `app:v2.4.1`; empty for latest, stable and the like. */
function tagVersion(reference: string): string {
  const tag = imageTag(reference);
  return /^v?\d+(\.\d+)*$/.test(tag) ? tag : '';
}

/** "3 Nov" for a build date; empty when it is missing or unreadable. */
function builtOn(iso: string | undefined): string {
  const when = iso ? new Date(iso) : null;
  return when && !Number.isNaN(when.getTime()) ? when.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' }) : '';
}

/** The headline of what an update changes: "2.4.1 → 2.5.0" when the images say their versions, else "Newer build of 2.4 (published 3 Nov)". Digests are for `digestLine`. */
export function updateHeadline(image: ImageUpdate): string {
  // Both tags have the same shape, so the same "v" prefix: "0.2.0 → 0.4.15".
  if (image.target) return `${imageTag(image.image)} → ${image.target}`;
  const from = image.currentVersion || tagVersion(image.image);
  const to = image.latestVersion;
  if (from && to && from !== to) return `${from} → ${to}`;
  if (to && !from) return `now → ${to}`;
  const base = from || imageTag(image.image);
  const date = builtOn(image.latestBuilt);
  return `Newer build${base ? ` of ${base}` : ''}${date ? ` (published ${date})` : ''}`;
}

/** The details line of an update: the image and the digests behind the headline. */
export function digestLine(image: ImageUpdate): string {
  if (image.target) return image.image;
  return [image.image, image.current && image.latest ? `${shortDigest(image.current)} → ${shortDigest(image.latest)}` : ''].filter(Boolean).join(' · ');
}

/** What the check found for one image, as a title and a line. */
export function describeImage(image: ImageUpdate): { title: string; detail: string; tone: 'info' | 'ok' | 'neutral' | 'warn' } {
  if (image.error) return { title: 'Could not check', detail: image.error, tone: 'warn' };
  if (image.skipped) return { title: 'Not checked', detail: `${image.skipped[0]?.toUpperCase() ?? ''}${image.skipped.slice(1)}.`, tone: 'neutral' };
  if (image.skippedVersion) return { title: 'Skipped', detail: `You chose to skip this version${image.target ? ` (${image.target})` : image.latest ? ` (${shortDigest(image.latest)})` : ''}. Yard offers the next one when it comes out.`, tone: 'neutral' };
  if (image.available && image.target) return { title: 'Update available', detail: `Version ${updateHeadline(image)} is out. Yard changes the tag in the compose file for you.`, tone: 'info' };
  if (image.available) {
    const tag = imageTag(image.image);
    return {
      title: 'Update available',
      detail: image.latestVersion && updateHeadline(image).includes('→') ? `Version ${updateHeadline(image)} is out.` : `A newer build of ${tag ? `the ${tag} tag` : 'this image'} is out${image.current && image.latest ? ` (${shortDigest(image.current)} → ${shortDigest(image.latest)})` : ''}.`,
      tone: 'info',
    };
  }
  return { title: 'Up to date', detail: 'This image is the one its tag points at.', tone: 'ok' };
}

/** The newer major version an app offers (with its own button), or empty when there is none or it was skipped. */
export function majorOffer(image: ImageUpdate): string {
  return image.major && !image.majorSkipped ? image.major : '';
}

export const POLICIES: readonly { value: UpdatePolicy; label: string; text: string }[] = [
  { value: 'ask', label: 'Ask me', text: 'Yard checks daily and tells you when an update is out. Nothing is installed until you press Update now.' },
  { value: 'patch', label: 'Patches only', text: 'Between 03:00 and 05:00 Yard installs small fixes by itself (for example 1.4.2 to 1.4.9, or a newer build of the 1.4 tag), only when the image has a tag with at least two version numbers. Never for latest or one-number tags like 16. Newer minor and major versions wait for you. If an update fails, Yard puts the old images back.' },
  { value: 'off', label: 'Off', text: 'Yard does not check this app. You can still press Check now.' },
];

/** The sentence under the policy control. */
export function policyText(policy: UpdatePolicy): string {
  return POLICIES.find((p) => p.value === policy)?.text ?? '';
}

export interface Outcome {
  tone: 'ok' | 'warn' | 'bad';
  title: string;
  detail: string;
}

/** How a run ended, in plain words. `error` is the job's own message, shown after the sentence. */
export function outcomeOf(result: RunResult, error = ''): Outcome {
  const why = error ? ` ${error}` : '';
  switch (result) {
    case 'updated':
      return { tone: 'ok', title: 'Updated', detail: 'The new images are running and every container is healthy.' };
    case 'rolled_back':
      return { tone: 'warn', title: 'Rolled back', detail: `The update did not work, so Yard put the old images back and the app is running as before.${why}` };
    case 'rollback_failed':
      return { tone: 'bad', title: 'Rollback failed', detail: `The update did not work and Yard could not put the old images back. The app may be down; check its logs.${why}` };
    case 'restored':
      return { tone: 'ok', title: 'Restored', detail: 'The app runs the images from that earlier run again.' };
    case 'failed':
      return { tone: 'bad', title: 'Failed', detail: `The rollback did not work. Yard put the app back as it was before.${why}` };
  }
}

/** What a finished job said when no History record is at hand yet. */
export function jobOutcome(kind: 'update' | 'rollback', status: string, error: string): Outcome {
  if (status === 'succeeded') return kind === 'update' ? { tone: 'ok', title: 'Done', detail: 'The update finished. See History for what changed.' } : outcomeOf('restored');
  return { tone: 'bad', title: kind === 'update' ? 'The update failed' : 'The rollback failed', detail: error || 'The job did not finish.' };
}

/** Who started a run: you, another person, or the nightly schedule. */
export function actorText(createdBy: string, meId: string | undefined): string {
  if (createdBy.startsWith('schedule:')) return 'Nightly schedule';
  if (createdBy.startsWith('user:')) return meId && createdBy === `user:${meId}` ? 'You' : 'Another admin';
  return createdBy || '—';
}

/** "immich-server v1.131.3" per service, or the short digest when the tag did not change. */
export function imageLines(images: readonly RunImage[]): { service: string; tag: string; digest: string }[] {
  return images.map((i) => ({ service: i.service, tag: imageTag(i.image), digest: shortDigest(i.digest || i.imageId) }));
}

/** What a run changed per service: the services whose image or build differs (before, after) and how many stayed the same. */
export function changeLines(run: Pick<HistoryRun, 'from' | 'to'>): { changed: { service: string; from: string; to: string; sameTag: boolean }[]; unchanged: number } {
  const before = new Map(run.from.map((i) => [i.service, i]));
  const changed: { service: string; from: string; to: string; sameTag: boolean }[] = [];
  let unchanged = 0;
  for (const after of run.to) {
    const was = before.get(after.service);
    const sameImage = was && was.image === after.image;
    const sameBuild = was && (was.imageId && after.imageId ? was.imageId === after.imageId : was.digest === after.digest);
    if (sameImage && sameBuild) {
      unchanged += 1;
      continue;
    }
    const label = (i: RunImage | undefined) => (i ? imageTag(i.image) || shortDigest(i.digest || i.imageId) : 'not there');
    changed.push({ service: after.service, from: label(was), to: label(after), sameTag: !!sameImage });
  }
  return { changed, unchanged };
}

/** A run's headline: "Update" or "Rollback". */
export function kindText(run: Pick<HistoryRun, 'kind'>): string {
  return run.kind === 'update' ? 'Update' : 'Rollback';
}

/** The chip of a run's result: a hue, an icon and a word. */
export function runStatus(result: RunResult): Status {
  switch (result) {
    case 'updated':
      return { tone: 'ok', icon: 'check', label: 'Updated' };
    case 'restored':
      return { tone: 'ok', icon: 'check', label: 'Restored' };
    case 'rolled_back':
      return { tone: 'warn', icon: 'restart', label: 'Rolled back' };
    case 'rollback_failed':
      return { tone: 'bad', icon: 'x', label: 'Rollback failed' };
    case 'failed':
      return { tone: 'bad', icon: 'x', label: 'Failed' };
  }
}
