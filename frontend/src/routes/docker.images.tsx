/**
 * @file docker.images.tsx
 * @description The /docker/images route: Docker's images and, under them, the Registries card for private images. A route may compose features; the features themselves never import each other.
 */
import { createFileRoute } from '@tanstack/react-router';
import { DockerPage } from '@/features/docker/DockerPage';
import { RegistriesCard } from '@/features/registries/RegistriesCard';

export const Route = createFileRoute('/docker/images')({
  component: function DockerImagesRoute() {
    return (
      <DockerPage kind="images">
        <RegistriesCard />
      </DockerPage>
    );
  },
});
