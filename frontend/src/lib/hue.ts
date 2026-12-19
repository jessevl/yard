/**
 * @file hue.ts
 * @description A person's hue from their login name, so the same person is the same color everywhere (red stays for failures).
 * Used by: People's tiles and the Shares avatars.
 */
const HUES = ['orange', 'blue', 'purple', 'green', 'teal', 'pink', 'brown', 'yellow'] as const;

export function hueOf(name: string): string {
  let sum = 0;
  for (const ch of name) sum = (sum * 31 + ch.charCodeAt(0)) % 997;
  return HUES[sum % HUES.length] ?? 'gray';
}
