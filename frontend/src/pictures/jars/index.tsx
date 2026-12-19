/**
 * @file index.tsx
 * @description The jars features use: a disk's jar, the jar of a filesystem Yard knows no disk for, or the dashed `new` jar of a disk that is not set up. Each takes optional `layers` (a kind and its percent of the disk) to stack the liquid by kind; without them the fill is one files layer at the level. Decoration only (aria-hidden): the page puts the name, use and state in words beside it.
 * Used by: features/storage/DisksPage, features/overview/OverviewCards.
 */
import { useState } from 'react';
import type { Disk } from '@/api';
import { JarSvg } from './JarSvg';
import { JAR_WIDTH, type JarLayer, type JarSize } from './jarGeometry';
import { filesystemJarModel, jarModel, type JarModel } from './model';

export type { JarLayer, JarSize } from './jarGeometry';

export function JarPicture({ model, size, layers, className = '' }: { model: JarModel; size: JarSize | number; layers?: readonly JarLayer[]; className?: string }) {
  return <JarSvg width={typeof size === 'number' ? size : JAR_WIDTH[size]} model={model} layers={layers} className={className} />;
}

/** The level last shown, kept so a reading just past a boundary does not flip the jar back and forth. */
function useHeldLevel(next: (prev: number | undefined) => JarModel): JarModel {
  const [held, setHeld] = useState<number | undefined>(undefined);
  const model = next(held);
  if (model.level !== held) setHeld(model.level);
  return model;
}

export function DiskJar({ disk, size, layers }: { disk: Disk; size: JarSize | number; layers?: readonly JarLayer[] }) {
  const model = useHeldLevel((prev) => jarModel(disk, prev));
  return <JarPicture model={model} size={size} layers={layers} />;
}

/** A small jar for a filesystem no known disk stands behind: used over total only, no crack, no lid. */
export function FilesystemJar({ used, total, layers }: { used: number; total: number; layers?: readonly JarLayer[] }) {
  const model = useHeldLevel((prev) => filesystemJarModel({ used, size: total }, prev));
  return <JarPicture model={model} size="small" layers={layers} />;
}

/** The jar of a disk that is not set up: dashed, with a plus. */
export function NewJar({ size = 'large' }: { size?: JarSize | number }) {
  return <JarSvg width={typeof size === 'number' ? size : JAR_WIDTH[size]} variant="new" />;
}
