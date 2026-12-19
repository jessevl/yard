/**
 * @file docker.containers.tsx
 * @description The /docker/containers route: Docker's containers, with a side panel per row (`?open=<id>`) and the Clean up menu.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DockerPage } from '@/features/docker/DockerPage';

export const Route = createFileRoute('/docker/containers')({
  component: function DockerContainersRoute() {
    return <DockerPage kind="containers" />;
  },
});
