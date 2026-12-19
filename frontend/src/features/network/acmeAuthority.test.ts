/**
 * @file acmeAuthority.test.ts
 * @description Known ACME directories show by name, others by host.
 */
import { describe, expect, it } from 'vitest';
import { acmeAuthorityName } from './acmeAuthority';

describe('acmeAuthorityName', () => {
  it('names the Lets Encrypt directories', () => {
    expect(acmeAuthorityName('https://acme-v02.api.letsencrypt.org/directory')).toBe("Let's Encrypt");
    expect(acmeAuthorityName('https://acme-staging-v02.api.letsencrypt.org/directory')).toContain('staging');
  });
  it('shows any other directory by its host', () => {
    expect(acmeAuthorityName('https://acme.zerossl.com/v2/DV90')).toBe('acme.zerossl.com');
    expect(acmeAuthorityName('https://ca.internal:9000/acme/directory')).toBe('ca.internal:9000');
  });
  it('falls back to the text for a non-URL', () => {
    expect(acmeAuthorityName('nonsense')).toBe('nonsense');
  });
});
