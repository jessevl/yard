/**
 * @file totp.ts
 * @description Small helpers for showing a TOTP key.
 * Used by: ui/TotpQr and the setup validation.
 */

/** The TOTP key in groups of four, as authenticator apps print it, so it can be typed by hand. */
export function groupSecret(secret: string): string[] {
  return secret.match(/.{1,4}/g) ?? [];
}
