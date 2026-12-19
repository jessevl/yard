/**
 * @file composeDraft.test.ts
 * @description The editor's pure rules: which issues become marks on lines, which variables still need an answer, the .env list sent to the server (masked secrets go back untouched, generated ones carry no value), when Deploy is allowed and why not, and the line a failed deploy points at.
 */
import { describe, expect, it } from 'vitest';
import type { Analysis, EnvEntry } from '@/api';
import { blankForm, buildEnv, cleanForm, deployCheck, errorLine, errorText, foldersToCreate, marksOf, unanswered } from './composeDraft';

function analysis(patch: Partial<Analysis> = {}): Analysis {
  return { valid: true, services: [], ports: [], folders: [], volumes: [], variables: [], warnings: [], errors: [], ...patch };
}

const password = { name: 'DB_PASSWORD', services: ['db'], status: 'missing' as const, secret: true, generate: true };

describe('marksOf', () => {
  it('marks errors and warnings that name a line, errors first, and skips the rest', () => {
    const marks = marksOf(
      analysis({
        errors: [
          { code: 'invalid', message: 'bad key', line: 4 },
          { code: 'invalid', message: 'no line' },
        ],
        warnings: [{ code: 'latest-tag', message: 'uses latest', line: 3 }],
      }),
    );
    expect(marks).toEqual([
      { line: 4, severity: 'error', message: 'bad key' },
      { line: 3, severity: 'warning', message: 'uses latest' },
    ]);
    expect(marksOf(null)).toEqual([]);
  });
});

describe('unanswered and buildEnv', () => {
  const a = analysis({ variables: [password, { name: 'TZ', services: ['app'], status: 'default', secret: false, generate: false }] });

  it('asks only for missing variables, and a typed or generated value answers it', () => {
    expect(unanswered(a, {}, []).map((v) => v.name)).toEqual(['DB_PASSWORD']);
    expect(unanswered(a, { DB_PASSWORD: { value: 'x', generate: false } }, [])).toEqual([]);
    expect(unanswered(a, { DB_PASSWORD: { value: '', generate: true } }, [])).toEqual([]);
    expect(unanswered(a, { DB_PASSWORD: { value: '', generate: false } }, [])).toHaveLength(1);
  });

  it('counts a secret Yard already holds as answered', () => {
    const held: EnvEntry[] = [{ name: 'DB_PASSWORD', value: '', secret: true, generate: false, masked: true }];
    expect(unanswered(a, {}, held)).toEqual([]);
  });

  it('sends a generated secret without a value and a typed one as typed', () => {
    expect(buildEnv(a, [], { DB_PASSWORD: { value: '', generate: true } })).toEqual([{ name: 'DB_PASSWORD', value: '', secret: true, generate: true, masked: false }]);
    expect(buildEnv(a, [], { DB_PASSWORD: { value: 'hunter2', generate: false } })).toEqual([{ name: 'DB_PASSWORD', value: 'hunter2', secret: true, generate: false, masked: false }]);
  });

  it('sends a held masked secret back masked, and drops variables the file no longer uses', () => {
    const held: EnvEntry[] = [
      { name: 'DB_PASSWORD', value: '', secret: true, generate: false, masked: true },
      { name: 'OLD', value: 'x', secret: false, generate: false, masked: false },
    ];
    expect(buildEnv(a, held, {})).toEqual([held[0]]);
  });
});

describe('deployCheck', () => {
  const base = { analysis: analysis(), analyzing: false, needsName: true, name: 'Mealie', unanswered: [] };

  it('allows a valid, named file with every value answered', () => {
    expect(deployCheck(base)).toEqual({ ok: true, reason: '' });
  });

  it('says why not', () => {
    expect(deployCheck({ ...base, name: ' ' }).reason).toMatch(/name/);
    expect(deployCheck({ ...base, needsName: false, name: '' }).ok).toBe(true);
    expect(deployCheck({ ...base, analysis: null }).reason).toMatch(/compose file/);
    expect(deployCheck({ ...base, analysis: null, analyzing: true }).reason).toMatch(/reading/);
    expect(deployCheck({ ...base, analysis: analysis({ valid: false, errors: [{ code: 'x', message: 'm', line: 1 }] }) }).reason).toMatch(/errors/);
    expect(deployCheck({ ...base, unanswered: [password] }).reason).toBe('DB_PASSWORD needs a value.');
  });
});

describe('failure lines and folders', () => {
  it('finds the line compose named and strips it from the headline', () => {
    const message = 'yaml: line 7: mapping values are not allowed (compose.yml, line 7)';
    expect(errorLine(message)).toBe(7);
    expect(errorText(message)).toBe('yaml: line 7: mapping values are not allowed');
    expect(errorLine('pull access denied')).toBeNull();
  });

  it('lists only folders Yard may create', () => {
    const a = analysis({
      folders: [
        { path: '/mnt/d/a', services: [], targets: [], kind: 'folder', exists: false, create: true },
        { path: '/mnt/d/b', services: [], targets: [], kind: 'folder', exists: true, create: false },
        { path: '/etc/x', services: [], targets: [], kind: 'system', exists: true, create: false },
      ],
    });
    expect(foldersToCreate(a)).toEqual(['/mnt/d/a']);
  });
});

describe('the single-container form', () => {
  it('leaves untouched rows out, so an empty port row is never "Port 0:0"', () => {
    const form = { ...blankForm(), image: 'ghcr.io/mealie:1', ports: [{ host: 0, container: 0, proto: 'tcp' as const }, { host: 9925, container: 9000, proto: 'tcp' as const }], folders: [{ path: '', target: '', readOnly: false }], env: [{ name: '', value: '', secret: false, generate: false }] };
    const clean = cleanForm(form);
    expect(clean.ports).toEqual([{ host: 9925, container: 9000, proto: 'tcp' }]);
    expect(clean.folders).toEqual([]);
    expect(clean.env).toEqual([]);
  });

  it('gives form words, never "Add a compose file first."', () => {
    const none = { analysis: null, analyzing: false, needsName: false, name: 'Mealie', unanswered: [], mode: 'container' as const };
    expect(deployCheck({ ...none, image: '' }).reason).toBe('Fill in the image to run.');
    expect(deployCheck({ ...none, image: 'nginx:1' }).reason).not.toMatch(/compose/i);
  });
});
