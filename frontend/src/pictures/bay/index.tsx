/**
 * @file index.tsx
 * @description An app's own bay as a sized picture box: the one hero picture of an app's page, so it carries a spoken label. The canvas loads lazily; the box is there at once, so the page does not jump.
 * Used by: features/apps/AppPicture.
 */
import { useMemo } from 'react';
import type { App } from '@/api';
import { lazyPicture, PictureBox } from '@frameer/clay/PictureBox';
import { appBayModel, bayLabel, type AppBayModel } from './model';

const AppBayCanvas = lazyPicture<{ model: AppBayModel }>(() => import('./AppBayCanvas').then((m) => ({ default: m.AppBayCanvas })));

export function AppBayPicture({ app, previous = false, className }: { app: App; previous?: boolean; className?: string }) {
  const { slug, containers, state, updateAvailable, icon, image, name } = app;
  // The model changes only when something the picture shows changes, not on every metrics sample of the app.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const model = useMemo(() => appBayModel(app, previous), [previous, slug, containers.length, state, updateAvailable, icon.hue, image, name]);
  return (
    <PictureBox label={bayLabel(app)} className={className}>
      <AppBayCanvas model={model} />
    </PictureBox>
  );
}
