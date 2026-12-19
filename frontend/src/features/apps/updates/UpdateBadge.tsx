/**
 * @file UpdateBadge.tsx
 * @description The "Update" badge next to an app's name: an up arrow and the word on the info hue, so it never relies on colour. Shown when the latest registry check found a newer image.
 * Used by: the Apps table and list and App detail.
 */
import { ArrowUp } from '@/icons/chrome';

export function UpdateBadge({ className = '' }: { className?: string }) {
  return (
    <span
      className={`inline-flex h-[22px] flex-shrink-0 items-center gap-1 whitespace-nowrap rounded-full px-2 text-[11.5px] font-[550] ${className}`}
      style={{ background: 'var(--hue-blue-fill)', color: 'var(--hue-blue-ink)' }}
      data-testid="update-badge"
      title="A newer image is available"
    >
      <ArrowUp className="h-3 w-3" strokeWidth={2.4} aria-hidden="true" />
      Update
    </span>
  );
}
