/**
 * @file deviceCheck.ts
 * @description "This device opens it": the browser asks for the home domain's own address for Yard (`https://<name>.<domain>/`) with a short timeout. A `no-cors` fetch cannot read the answer, only learn whether one came: it resolves when the name was found and the certificate trusted, and rejects on a DNS miss, a refused connection, a certificate error or the timeout. On the address itself the page being open is the answer.
 * Used by: ThisDevice.
 */
export type DeviceCheck = 'ok' | 'failed';

export async function checkThisDevice(host: string, timeoutMs = 4000): Promise<DeviceCheck> {
  if (typeof location !== 'undefined' && location.hostname === host) return 'ok';
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    await fetch(`https://${host}/`, { mode: 'no-cors', cache: 'no-store', signal: controller.signal });
    return 'ok';
  } catch {
    return 'failed';
  } finally {
    clearTimeout(timer);
  }
}

/** The address a phone opens to run the same check: Yard's own page on the domain, which only loads when the name, the route and the certificate work where the phone is. */
export function phoneCheckUrl(host: string): string {
  return `https://${host}/network/addresses?check=1`;
}
