/**
 * @file index.tsx
 * @description The band at the top of the first-run card: 180 px high (140 on a phone), a sized box that renders before the canvas chunk arrives. Decoration only: the step's title says where the person is.
 * Used by: features/firstrun/SetupWizard.tsx.
 */
import { useIsMobile } from '@frameer/shell/useShellMode';
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';
import type { ColourKey } from '../kit/palette';
import type { FirstRunStage } from './stage';

type Props = { stage: FirstRunStage; disks: number; app: ColourKey | null };

const Canvas = lazyPicture<Props>(() => import('./FirstRunCanvas').then((m) => ({ default: m.FirstRunCanvas })));

export function FirstRunPicture({ stage, disks, app }: Props) {
  const mobile = useIsMobile();
  return (
    <PictureBox className={`w-full basis-full border-b border-[var(--line)] bg-[var(--paper-2)] ${mobile ? 'h-[140px]' : 'h-[180px]'}`}>
      <Canvas stage={stage} disks={disks} app={app} />
    </PictureBox>
  );
}
