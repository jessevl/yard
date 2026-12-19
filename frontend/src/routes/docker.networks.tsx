/**
 * @file docker.networks.tsx
 * @description The /docker/networks route: Docker's networks, with a side panel per row (`?open=<id>`) and the Clean up menu.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DockerPage } from '@/features/docker/DockerPage';

export const Route = createFileRoute('/docker/networks')({
  component: function DockerNetworksRoute() {
    return <DockerPage kind="networks" />;
  },
});
