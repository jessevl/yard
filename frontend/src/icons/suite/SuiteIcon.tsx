/**
 * @file SuiteIcon.tsx
 * @description The own icon of a suite app (Harbour, Drift, Lighthouse, Reel), copied from each app's repo (`app-icon-no-backdrop.svg`) by `npm run suite-icons`. Drawn as an image, so the SVGs' internal ids never clash on one page. The white paper icon without the backdrop sheets, at every size. Decoration: the app's name sits beside it.
 * Used by: AppIcon (ui/controls), the Pre-built apps rows and the first-run apps step.
 */
import driftIcon from './drift-icon.svg';
import harbourIcon from './harbour-icon.svg';
import lighthouseIcon from './lighthouse-icon.svg';
import reelIcon from './reel-icon.svg';
import type { SuiteIconId } from './suiteIconId';

const FILES: Record<SuiteIconId, string> = { drift: driftIcon, harbour: harbourIcon, lighthouse: lighthouseIcon, reel: reelIcon };

export function SuiteIcon({ id, size, muted = false }: { id: SuiteIconId; size: number; muted?: boolean }) {
  return (
    <img
      src={FILES[id]}
      alt=""
      aria-hidden="true"
      width={size}
      height={size}
      draggable={false}
      data-testid={`suite-icon-${id}`}
      className={`flex-shrink-0 select-none ${muted ? 'opacity-60 grayscale' : ''}`}
      style={{ width: size, height: size }}
    />
  );
}
