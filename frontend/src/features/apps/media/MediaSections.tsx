/**
 * @file MediaSections.tsx
 * @description The media apps' own section of the app panel: "Folders" (the media folder each app keeps, with a warning and a one-click fix when they differ) and "Sign-in" (user name, password reset, API key). It reads the app's media record when it opens and again whenever a job from these sections ends.
 * Used by: AppPanel.
 */
import { useEffect } from 'react';
import { useMediaStore } from '@/stores/mediaStore';
import { mediaName } from '@/lib/mediaText';
import { ErrorLine } from '@/ui/Page';
import { PanelSection } from '@/ui/Property';
import { MediaFolders } from './MediaFolders';
import { MediaSignIn } from './MediaSignIn';

export function MediaSections({ id }: { id: string }) {
  const app = useMediaStore((s) => s.apps[id]);
  const error = useMediaStore((s) => s.appError[id]);
  useEffect(() => {
    void useMediaStore.getState().loadApp(id);
  }, [id]);
  return (
    <>
      {app ? (
        <PanelSection title="Folders">
          <MediaFolders id={id} folders={app.folders} />
        </PanelSection>
      ) : null}
      <PanelSection title="Sign-in">
        <ErrorLine message={error} />
        <MediaSignIn id={id} name={mediaName(id)} app={app} />
      </PanelSection>
    </>
  );
}
