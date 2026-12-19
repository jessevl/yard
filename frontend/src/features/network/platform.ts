/**
 * @file platform.ts
 * @description Which device's trust steps to open first, guessed from the browser's user agent. A guess only: the person can pick any platform.
 * Used by: TrustCard.
 */

/** The id of the platform the server lists steps for (`mac`, `windows`, `ios`, `android`, `linux`). */
export function guessPlatform(userAgent: string): string {
  const ua = userAgent.toLowerCase();
  if (/iphone|ipad|ipod/.test(ua)) return 'ios';
  if (ua.includes('android')) return 'android';
  if (ua.includes('windows')) return 'windows';
  if (ua.includes('mac os') || ua.includes('macintosh')) return 'mac';
  if (ua.includes('linux') || ua.includes('x11')) return 'linux';
  return 'mac';
}
