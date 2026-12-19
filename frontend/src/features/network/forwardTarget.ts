/**
 * @file forwardTarget.ts
 * @description Reading and checking the addresses of the forward-auth page: where to return to (from the query) and where the server sends the browser. Only absolute http(s) addresses are ever followed.
 * Used by: ForwardAuthPage.
 */

/** The address to return to, from the query string: an absolute http(s) address, or nothing. */
export function readReturnTarget(search: string): string | null {
  const rd = new URLSearchParams(search).get('rd');
  if (!rd) return null;
  try {
    const url = new URL(rd);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.toString() : null;
  } catch {
    return null;
  }
}

/** Only an http(s) address is followed, whatever the server sent. */
export function safeDestination(url: string): string | null {
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'https:' || parsed.protocol === 'http:' ? parsed.toString() : null;
  } catch {
    return null;
  }
}

export function hostOf(address: string): string {
  try {
    return new URL(address).host;
  } catch {
    return '';
  }
}
