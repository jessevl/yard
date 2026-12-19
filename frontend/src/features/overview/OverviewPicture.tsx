/**
 * @file OverviewPicture.tsx
 * @description The yard at the top of Overview. On a desktop it is a band at least 200 px tall with no card around it, full width or, on a wide screen, the left half beside the stat tiles and as tall as they are; on a phone it is 150 px tall, faded into the paper at its foot and pulled 44 px under what follows, so the attention strip sits over its foot. The picture is an image with the yard's generated label, and until the first app list arrives it is the stacking containers of the start screen; the attention strip below keeps every word.
 * Used by: OverviewPage.
 */
import { StackingPicture } from '@/pictures/loading';
import { YardPicture } from '@/pictures/yard';
import { yardLabel, type YardModel } from '@/pictures/yard/model';
import { useYardModel } from '@/pictures/yard/useYardModel';

/** The yard, or containers stacking in its place until the first app list arrives; the label is the same either way. */
function Picture({ model, className }: { model: YardModel; className: string }) {
  if (!model.loading) return <YardPicture model={model} className={className} />;
  return (
    <div role="img" aria-label={yardLabel(model)} className={`flex items-center justify-center ${className}`}>
      <StackingPicture />
    </div>
  );
}

export function OverviewPicture({ mobile }: { mobile: boolean }) {
  const model = useYardModel();
  if (mobile) {
    // Below what follows (-z-1, inside the stage's isolated paper layer), so the tiles stay on top when no attention strip covers the foot.
    return (
      <div className="relative -z-[1] -mb-[44px]" data-testid="overview-picture">
        <Picture model={model} className="h-[150px] w-full" />
        <div
          aria-hidden="true"
          data-testid="overview-picture-fade"
          className="pointer-events-none absolute inset-0"
          style={{ backgroundImage: 'linear-gradient(180deg, transparent 45%, var(--paper) 92%)' }}
        />
      </div>
    );
  }
  return (
    <div className="flex overflow-hidden rounded-[var(--radius-card)]" data-testid="overview-picture">
      <Picture model={model} className="min-h-[200px] w-full flex-1" />
    </div>
  );
}
