/**
 * @file index.tsx
 * @description Yard's empty-state pictures. `YardEmptyPictures` gives every Frameer EmptyState a clay picture by kind (folder, search, recent and activity, clear, shared); `EmptyScene` overrides it for a page's own "what is coming" scene (apps, backups, people). The canvases load lazily, so the clay kit stays out of the entry chunk; the sized box is there at once. All pictures are decoration: the EmptyState's words carry the meaning.
 * Used by: shell/RootLayout.tsx, shell/SectionEmpty.tsx and the Overview, Backups and People empty states.
 */
import type { ReactNode } from 'react';
import { EmptyPictures, type EmptyKind, type EmptySize } from '@frameer/components/ui/EmptyState';
import { PictureBox, lazyPicture } from '@frameer/clay/PictureBox';
import type { EmptySceneName } from './drawEmpty';

const Canvas = lazyPicture(() => import('./EmptyCanvas'));

/** The scene each kind of emptiness shows; kinds not listed keep Frameer's own art. */
const SCENE_OF: Partial<Record<EmptyKind, EmptySceneName>> = {
  folder: 'folder',
  search: 'search',
  recent: 'quiet',
  activity: 'quiet',
  clear: 'clear',
  shared: 'mail',
};

function Picture({ scene, size }: { scene: EmptySceneName; size: EmptySize }) {
  return (
    <PictureBox className="h-full w-full">
      <Canvas scene={scene} size={size} />
    </PictureBox>
  );
}

/** Gives every EmptyState below it its clay picture. */
export function YardEmptyPictures({ children }: { children: ReactNode }) {
  return (
    <EmptyPictures
      picture={(kind, size) => {
        const scene = SCENE_OF[kind];
        return scene ? <Picture scene={scene} size={size} /> : null;
      }}
    >
      {children}
    </EmptyPictures>
  );
}

/** A page's own dashed scene for every EmptyState inside, whatever its kind; `null` leaves the root pictures alone. */
export function EmptyScene({ scene, children }: { scene: 'apps' | 'backups' | 'people' | null; children: ReactNode }) {
  if (!scene) return <>{children}</>;
  return <EmptyPictures picture={(_kind, size) => <Picture scene={scene} size={size} />}>{children}</EmptyPictures>;
}
