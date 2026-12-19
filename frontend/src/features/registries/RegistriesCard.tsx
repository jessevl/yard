/**
 * @file RegistriesCard.tsx
 * @description Private registries on the Docker images page: a card around the shared sign-ins (src/ui/RegistrySignIns), which Yard uses to check and pull private images.
 * Used by: the /docker/images route.
 */
import { Card, CardHeader } from '@/ui/Card';
import { RegistrySignIns } from '@/ui/RegistrySignIns';

export function RegistriesCard() {
  return (
    <Card label="Registries">
      <CardHeader title="Registries" meta="Private images" />
      <p className="text-[13px] text-[var(--ink-2)]">
        Sign in to a registry that holds private images, such as ghcr.io or Docker Hub, so Yard can check them for updates and pull them. The password or token is sealed on this server and never shown again.
      </p>
      <RegistrySignIns />
    </Card>
  );
}
