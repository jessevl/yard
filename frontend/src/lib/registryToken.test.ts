/**
 * @file registryToken.test.ts
 * @description The warning for a token ghcr.io cannot use: a fine-grained GitHub token (github_pat_…) passes the sign-in test but every pull is denied.
 */
import { describe, expect, it } from 'vitest';
import { tokenAdvice } from './registryToken';

describe('tokenAdvice', () => {
  it('warns about a fine-grained GitHub token for ghcr.io, however the host is typed', () => {
    for (const host of ['ghcr.io', ' GHCR.io ', 'https://ghcr.io/']) {
      expect(tokenAdvice(host, 'github_pat_11ABCDEF')).toMatch(/classic token/);
    }
  });

  it('says nothing about a classic token or another registry', () => {
    expect(tokenAdvice('ghcr.io', 'ghp_abcdef')).toBeNull();
    expect(tokenAdvice('docker.io', 'github_pat_11ABCDEF')).toBeNull();
    expect(tokenAdvice('', '')).toBeNull();
  });
});
