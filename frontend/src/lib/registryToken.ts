/**
 * @file registryToken.ts
 * @description Advice about a registry token before it is saved: ghcr.io refuses GitHub's fine-grained tokens (github_pat_…) for packages, so every pull is denied although the sign-in test passes. Pure, so it is tested alone.
 * Used by: src/ui/RegistrySignIns.
 */

/** Advice for a token that cannot work: GitHub's fine-grained tokens are refused by ghcr.io for packages. */
export function tokenAdvice(host: string, secret: string): string | null {
  const h = host.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '');
  if (h === 'ghcr.io' && secret.trim().startsWith('github_pat_')) {
    return 'This is a fine-grained GitHub token, and ghcr.io does not accept those for packages: pulls are denied even when the test passes. Use a classic token (it starts with ghp_) with only the read:packages scope.';
  }
  return null;
}
