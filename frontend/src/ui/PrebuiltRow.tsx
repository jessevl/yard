/**
 * @file PrebuiltRow.tsx
 * @description One row of the Pre-built apps list, shared by the page and the first-run apps step: the app's icon (the suite app's own icon, a glass tile for a media app, or the letters the Apps list shows for a suite app that ships no icon yet; 48 px), its name and one line, its state as a dot and a word (or "Not installed" as plain text), the placement line ("Databases on system · files on data1") and a slot for what to do: Open, Install, or a tick box in the wizard. Rows below it (install form, setup status) go in `children`.
 * Used by: the Pre-built apps page and the first-run apps step.
 */
import type { ReactNode } from 'react';
import type { Status } from '@/ui/status';
import { MediaMark } from '@/icons/MediaMark';
import { isMediaId } from '@/icons/mediaMarks';
import { SuiteIcon } from '@/icons/suite/SuiteIcon';
import { suiteIconId } from '@/icons/suite/suiteIconId';
import { StatusDotWord } from '@/ui/StatusDotWord';
import { AppIcon } from '@/ui/controls';

interface Props {
  id: string;
  name: string;
  summary: string;
  /** The state chip; null reads "Not installed". Omitted entirely with `hideState` (the wizard's picker). */
  status?: Status | null;
  hideState?: boolean;
  placement?: string;
  /** A tick box, in front of the picture. */
  lead?: ReactNode;
  /** The row's action. */
  action?: ReactNode;
  /** A small word kept on the name's line, even on a phone. */
  badge?: ReactNode;
  children?: ReactNode;
}

export function PrebuiltRow({ id, name, summary, status, hideState = false, placement, lead, action, badge, children }: Props) {
  return (
    <li className="flex flex-col gap-2 border-t border-[var(--line)] py-3 first:border-t-0" data-testid={`prebuilt-row-${id}`}>
      <div className="flex flex-wrap items-center gap-3">
        {lead}
        <PrebuiltMark id={id} name={name} size={48} />
        <div className="min-w-0 flex-[1_1_140px]">
          <div className="flex items-baseline gap-2">
            <b className="min-w-0 text-[14px] font-semibold text-[var(--ink)]">{name}</b>
            {badge}
          </div>
          <p className="text-[12.5px] text-[var(--ink-2)]">{summary}</p>
          {placement ? <p className="text-[12px] text-[var(--ink-2)]">{placement}</p> : null}
        </div>
        {hideState ? null : status ? <StatusDotWord status={status} /> : <span className="text-[13px] text-[var(--ink-2)]">Not installed</span>}
        {action}
      </div>
      {children}
    </li>
  );
}

/**
 * The picture of a pre-built app: its own icon, a media app's glass tile, or, for a suite app that ships no icon yet
 * the two letters and hue the Apps list gives it, so the two screens agree.
 */
export function PrebuiltMark({ id, name, size }: { id: string; name: string; size: 48 | 52 }) {
  if (isMediaId(id)) return <MediaMark id={id} size={size} />;
  const suite = suiteIconId({ id });
  if (suite) return <SuiteIcon id={suite} size={size} />;
  return <AppIcon initials={name.slice(0, 2)} hue={FALLBACK_HUES[id] ?? 'gray'} size="lg" />;
}

/** The hue the Apps list picks from the slug (icon in backend/internal/apps/model.go), for the apps that show letters here. */
const FALLBACK_HUES: Record<string, string> = { reel: 'green' };
