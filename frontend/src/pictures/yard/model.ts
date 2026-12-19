/**
 * @file model.ts
 * @description What the yard on Overview shows, made from what Yard already knows (apps, open alerts, the host summary, the backups overview): up to six bays in fixed slots, the app the crane works on, what needs a look, the crates waiting at the gate, and the label a screen reader gets. Pure, so the picture and its words are tested without stores or a canvas. A problem is never only in the picture: every alert it shows is also in the attention strip.
 * Used by: pictures/yard (drawYard, YardCanvas, index, useYardModel) and later layers (weather, power, trees).
 */
import type { Alert, App, BackupsOverview, HostSummary } from '@/api';
import { healthStatus } from '@/lib/backupText';
import { bayOf, type BayModel } from '../kit/model';
import type { ColourKey } from '../kit/palette';
import { treesFor } from '../kit/steps';

export interface YardProblem {
  /** A bay's app slug, or `office` for the box itself (host-level problems). */
  target: string;
  level: 'warn' | 'bad';
  /** The sentence for the label ("Paperless is restarting"). */
  text: string;
}

export interface YardModel {
  /** One entry per slot (index = slot, see layout.ts); null where a slot stays empty. No holes while no app is being worked on. */
  bays: Array<BayModel | null>;
  /** Apps that did not fit the six slots. */
  more: number;
  /** The slug of the app the crane works on (restarting, updating or deploying), one at a time. */
  crane: string | null;
  /** The office's light: the worst host-level problem. */
  office: 'warn' | 'bad' | null;
  problems: YardProblem[];
  /** Colours of the apps with an update waiting at the gate (at most 5). */
  crates: ColourKey[];
  backup: 'idle' | 'running' | 'failed';
  trees: number;
  power: 'on' | 'dark' | 'waking';
  working: boolean;
  hovered: string | null;
  loading: boolean;
}

export const BAY_SLOTS = 6;
/** The crane stands beside this slot (the back right). */
export const CRANE_SLOT = 5;
const MAX_PROBLEMS = 3;
const MAX_CRATES = 5;
/** A box that booted less than 15 minutes ago is still waking. */
const WAKING_SECONDS = 900;

export interface YardInput {
  apps: App[] | null;
  alerts: Alert[];
  summary: HostSummary | null;
  backups: BackupsOverview | null;
  offline: boolean;
  hovered: string | null;
}

const byName = (a: BayModel, b: BayModel) => a.name.localeCompare(b.name);

function urgency(b: BayModel, pinned: Set<string>): number {
  if (b.state === 'failed') return 0;
  if (b.state === 'warn') return 1;
  return pinned.has(b.slug) ? 2 : 3;
}

function backupState(overview: BackupsOverview | null): YardModel['backup'] {
  const jobs = overview?.jobs ?? [];
  if (jobs.some((j) => j.status.running || healthStatus(j.status.status).icon === 'spin')) return 'running';
  if (jobs.some((j) => healthStatus(j.status.status).tone === 'bad')) return 'failed';
  return 'idle';
}

const APP_LINK = /^\/apps\/([^/?#]+)/;

const STATE_TEXT: Record<string, string> = { restarting: 'is restarting', unhealthy: 'is not healthy', failed: 'has failed', waiting: 'is waiting for a disk' };

export function yardModel(input: YardInput): YardModel {
  const { apps, alerts, summary, backups, offline, hovered } = input;
  const live = (apps ?? []).filter((a) => !a.ignored);
  const bayList = live.map(bayOf);
  const pinned = new Set(live.filter((a) => a.pinned).map((a) => a.slug));
  const stateOf = new Map(live.map((a) => [a.slug, a.state]));

  // The crane works on the first app (by name) that is restarting or busy.
  const crane = [...bayList].sort(byName).find((b) => stateOf.get(b.slug) === 'restarting' || b.state === 'busy') ?? null;
  const rest = bayList.filter((b) => b !== crane).sort((a, b) => urgency(a, pinned) - urgency(b, pinned) || byName(a, b));
  const room = crane ? CRANE_SLOT : BAY_SLOTS;
  const bays: Array<BayModel | null> = rest.slice(0, room);
  if (crane) {
    while (bays.length < CRANE_SLOT) bays.push(null);
    bays.push(crane);
  }
  const more = bayList.length - bays.filter(Boolean).length;
  const onBay = new Set(bays.flatMap((b) => (b ? [b.slug] : [])));

  const found: YardProblem[] = [];
  for (const a of alerts) {
    const slug = APP_LINK.exec(a.link)?.[1];
    found.push({ target: slug && onBay.has(slug) ? slug : 'office', level: a.level === 'failed' ? 'bad' : 'warn', text: a.title });
  }
  for (const b of bays) {
    if (!b || (b.state !== 'failed' && b.state !== 'warn')) continue;
    const word = STATE_TEXT[stateOf.get(b.slug) ?? ''] ?? 'needs a look';
    found.push({ target: b.slug, level: b.state === 'failed' ? 'bad' : 'warn', text: `${b.name} ${word}` });
  }
  // One entry per target, the worst; a bay's own alert wins over the state sentence when both are as bad.
  const worst = new Map<string, YardProblem>();
  for (const p of found) {
    const known = worst.get(p.target);
    if (!known || (known.level === 'warn' && p.level === 'bad')) worst.set(p.target, p);
  }
  const problems = [...worst.values()].sort((a, b) => (a.level === b.level ? 0 : a.level === 'bad' ? -1 : 1)).slice(0, MAX_PROBLEMS);
  const officeLevels = found.filter((p) => p.target === 'office').map((p) => p.level);
  const office = officeLevels.includes('bad') ? 'bad' : officeLevels.includes('warn') ? 'warn' : null;

  const backup = backupState(backups);
  const uptime = summary?.uptime ?? 0;
  const unsettled = live.some((a) => a.managed && a.state !== 'running' && a.state !== 'stopped');
  const power = offline ? 'dark' : summary && uptime < WAKING_SECONDS && unsettled ? 'waking' : 'on';

  return {
    bays,
    more,
    crane: crane?.slug ?? null,
    office,
    problems,
    crates: live.filter((a) => a.updateAvailable).slice(0, MAX_CRATES).map((a) => bayOf(a).colour),
    backup,
    trees: summary ? treesFor(uptime) : 0,
    power,
    working: bayList.some((b) => b.state === 'busy') || backup === 'running',
    hovered,
    loading: apps === null,
  };
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** The words of the picture for a screen reader: problems first, then what waits at the gate, then the backup. */
export function yardLabel(m: YardModel): string {
  if (m.loading) return 'The yard is being read.';
  const shown = m.bays.filter(Boolean).length;
  const total = shown + m.more;
  const calm = m.problems.length === 0 && m.crates.length === 0 && m.backup === 'idle';
  if (calm && total > 0 && m.bays.every((b) => !b || b.state === 'running')) return `The yard: ${plural(total, 'app', 'apps')}, all running.`;
  const parts: string[] = [];
  if (total === 0) parts.push('The yard: no apps yet.');
  else parts.push(m.more > 0 ? `The yard: ${shown} of ${plural(total, 'app', 'apps')}.` : `The yard: ${plural(total, 'app', 'apps')}.`);
  for (const p of m.problems) parts.push(`${p.text}.`);
  if (m.crates.length > 0) parts.push(m.crates.length === 1 ? '1 update is waiting at the gate.' : `${m.crates.length} updates are waiting at the gate.`);
  if (m.backup === 'failed') parts.push('A backup failed.');
  else if (m.backup === 'running') parts.push('A backup is running.');
  return parts.join(' ');
}
