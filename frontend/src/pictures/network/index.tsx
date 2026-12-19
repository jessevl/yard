/**
 * @file index.tsx
 * @description The ways into the yard as sized picture boxes: `WayPicture` (72 by 56, one way; the public gate has a light for its certificate) and `RingsPicture` (the rings of reach with a puck per route, filling the box it is given). Both are decoration: the page's own words carry the meaning. The canvases load lazily, so the clay kit stays out of the entry chunk.
 * Used by: ReachCard, RoutesTab, AwayPage, AddressPlate.
 */
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import type { RingsModel, WayName, WaysModel } from './model';

const WayCanvas = lazyPicture<{ way: WayName; model: WaysModel }>(() => import('./WayCanvas').then((m) => ({ default: m.WayCanvas })));
const RingsCanvas = lazyPicture<{ model: RingsModel }>(() => import('./RingsCanvas').then((m) => ({ default: m.RingsCanvas })));

export function WayPicture({ way, model, className = '' }: { way: WayName; model: WaysModel; className?: string }) {
  return (
    <PictureBox className={`h-[56px] w-[72px] flex-shrink-0 ${className}`} >
      <WayCanvas way={way} model={model} />
    </PictureBox>
  );
}

export function RingsPicture({ model, className }: { model: RingsModel; className?: string }) {
  return (
    <PictureBox className={className}>
      <RingsCanvas model={model} />
    </PictureBox>
  );
}
