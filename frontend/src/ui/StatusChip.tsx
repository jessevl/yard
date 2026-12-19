/**
 * @file StatusChip.tsx
 * @description The status chip and dot. A chip is a pill in a hue's fill and ink with an icon and a word; a dot is the hue's stroke, always next to a word or with a label for screen readers. Color is never the only cue.
 * Used by: the Overview, Apps, App detail, Alerts and Docker screens.
 */
import type { CSSProperties } from 'react';
import { Activity, AlertTriangle, ArrowUp, Check, Loader2, RotateCcw, Square, X } from '@/icons/chrome';
import { TONE_HUE, type Status, type StatusIcon, type Tone } from './status';

const ICONS: Record<Exclude<StatusIcon, 'dot'>, typeof Check> = {
  check: Check,
  heart: Activity,
  alert: AlertTriangle,
  x: X,
  up: ArrowUp,
  restart: RotateCcw,
  stop: Square,
  spin: Loader2,
};

/** A dot in the tone's stroke. Without `label` it is decorative and the word next to it carries the meaning. */
export function StatusDot({ tone, label, className = '' }: { tone: Tone; label?: string; className?: string }) {
  const style = { background: `var(--hue-${TONE_HUE[tone]}-stroke)` } as CSSProperties;
  return (
    <span
      className={`inline-block h-2 w-2 flex-shrink-0 rounded-full ${className}`}
      style={style}
      data-tone={tone}
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    />
  );
}

interface StatusChipProps {
  status: Status;
  /** Shows only the icon; the word becomes the accessible name. */
  iconOnly?: boolean;
  className?: string;
}

export function StatusChip({ status, iconOnly = false, className = '' }: StatusChipProps) {
  const hue = TONE_HUE[status.tone];
  const style = { background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` } as CSSProperties;
  const Icon = status.icon === 'dot' ? null : ICONS[status.icon];
  return (
    <span
      className={`inline-flex h-6 flex-shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full text-xs font-[550] ${iconOnly ? 'w-6 justify-center' : 'pl-2 pr-[9px]'} ${className}`}
      style={style}
      data-tone={status.tone}
      data-icon={status.icon}
      {...(iconOnly ? { role: 'img', 'aria-label': status.label } : {})}
    >
      {Icon ? <Icon className={`h-[13px] w-[13px] flex-shrink-0 ${status.icon === 'spin' ? 'motion-safe:animate-spin' : ''}`} strokeWidth={2.2} aria-hidden="true" /> : <StatusDot tone={status.tone} />}
      {iconOnly ? null : status.label}
    </span>
  );
}
