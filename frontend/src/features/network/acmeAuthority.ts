/**
 * @file acmeAuthority.ts
 * @description Names the ACME certificate authority for people: the two Let's Encrypt directories by name, any other directory by its host, so the raw URL can be secondary detail.
 * Used by: the Domains and HTTPS tab.
 */
const KNOWN: Record<string, string> = {
  'https://acme-v02.api.letsencrypt.org/directory': "Let's Encrypt",
  'https://acme-staging-v02.api.letsencrypt.org/directory': "Let's Encrypt staging (test certificates)",
};

export function acmeAuthorityName(directory: string): string {
  const known = KNOWN[directory.trim()];
  if (known) return known;
  try {
    return new URL(directory).host || directory;
  } catch {
    return directory;
  }
}
