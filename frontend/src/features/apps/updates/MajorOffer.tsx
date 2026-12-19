/**
 * @file MajorOffer.tsx
 * @description The newer major version of an app: a major step can need data migration, so Yard never takes it in Update all or on its own. This line says so with the release notes link and has its own button, which runs the same update to that major version.
 * Used by: UpdatesCard and ReviewUpdateDialog.
 */
import type { ImageUpdate } from '@/api';
import { ExternalLink } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { majorOffer } from './updateText';

const LINK = 'inline-flex items-center gap-1 rounded-sm text-[12.5px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

export function MajorOffer({ image, name, disabled, onUpdate }: { image: ImageUpdate; name: string; disabled?: boolean; onUpdate: () => void }) {
  const major = majorOffer(image);
  if (!major) return null;
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-[var(--radius-list)] border border-[var(--line)] px-3 py-2" data-testid={`major-${image.service}`}>
      <span className="min-w-0 flex-[1_1_220px] text-[12.5px] text-[var(--ink)]">
        Newer major version <span className="font-mono">{major}</span>: read What’s new first.{' '}
        {image.notes ? (
          <a className={LINK} href={image.notes} target="_blank" rel="noreferrer">
            What’s new
            <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
            <span className="sr-only">(new tab)</span>
          </a>
        ) : null}
      </span>
      <button type="button" className={OUTLINE_BUTTON} disabled={disabled} aria-label={`Update ${name} to major version ${major}`} onClick={onUpdate}>
        Update to {major}
      </button>
    </div>
  );
}
