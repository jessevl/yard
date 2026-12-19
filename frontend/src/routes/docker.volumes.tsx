/**
 * @file docker.volumes.tsx
 * @description The /docker/volumes route: Docker's volumes, with a side panel per row (`?open=<id>`) and the Clean up menu.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DockerPage } from '@/features/docker/DockerPage';

export const Route = createFileRoute('/docker/volumes')({
  component: function DockerVolumesRoute() {
    return <DockerPage kind="volumes" />;
  },
});
