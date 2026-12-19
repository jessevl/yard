/**
 * @file useCredentialsTest.ts
 * @description Tests the pasted token live, before anything is saved: once the credentials are complete (after a short pause in typing) it asks the server to find the zone, write a test record and delete it, then how many domains the token can list. The answer is `ok` (with the count, when the provider can list), `failed` with the provider's own words, or `testing`. A newer attempt replaces an older one that is still running.
 * Used by: HomeSheet.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { listHomeDomains, requestErrorMessage, testHomeDomain, type HomeInput } from '@/api';

export type TestState =
  | { phase: 'idle' }
  | { phase: 'testing' }
  | { phase: 'ok'; count: number | null }
  | { phase: 'failed'; message: string };

const PAUSE_MS = 700;

/** The sentence for a failed test: which step stopped and what the provider said. */
function failure(steps: { step: string; ok: boolean; detail: string }[], providerLabel: string, domain: string): string {
  const bad = steps.find((s) => !s.ok);
  const what = bad?.step === 'write' ? `write a test record in ${domain}` : bad?.step === 'delete' ? `remove its test record in ${domain}` : `find ${domain} in this ${providerLabel} account`;
  return `${providerLabel} did not let Yard ${what}${bad?.detail ? `: ${bad.detail}` : '.'}`;
}

export function useCredentialsTest(input: HomeInput | null, providerLabel: string, domain: string, key: string) {
  // The answer is kept with the edit it belongs to, so a changed token reads as "not tested" without resetting state in an effect.
  const [held, setHeld] = useState<{ key: string; state: TestState }>({ key: '', state: { phase: 'idle' } });
  const run = useRef(0);
  const latest = useRef({ input, providerLabel, domain, key });
  useEffect(() => {
    latest.current = { input, providerLabel, domain, key };
  });

  const test = useCallback(async () => {
    const { input: body, providerLabel: label, domain: apex, key: mine } = latest.current;
    if (!body) return;
    const turn = ++run.current;
    const put = (state: TestState) => turn === run.current && setHeld({ key: mine, state });
    put({ phase: 'testing' });
    try {
      const result = await testHomeDomain({ ...body, domain: apex });
      if (!result.ok) {
        put({ phase: 'failed', message: failure(result.steps, label, apex) });
        return;
      }
      let count: number | null = null;
      try {
        const listed = await listHomeDomains({ ...body, domain: apex });
        if (listed.listed) count = listed.domains.length;
      } catch {
        count = null;
      }
      put({ phase: 'ok', count });
    } catch (reason) {
      put({ phase: 'failed', message: requestErrorMessage(reason, 'Yard could not ask the provider.') });
    }
  }, []);

  // `key` changes with every edit of the credentials; `input` is null while they are incomplete.
  const ready = input !== null;
  useEffect(() => {
    if (!ready) return;
    const timer = setTimeout(() => void test(), PAUSE_MS);
    return () => {
      clearTimeout(timer);
      run.current += 1;
    };
  }, [key, ready, test]);

  return { state: ready && held.key === key ? held.state : ({ phase: 'idle' } as TestState), test };
}
