/**
 * @file settingsText.test.ts
 * @description The Settings tab's rows become changes: a masked secret is only kept, replaced or generated, a new secret-looking name is a secret, empty rows are dropped, and memory sizes are written the way the file wants.
 */
import { describe, expect, it } from 'vitest';
import { completeFolders, completePorts, envChangesOf, isSecretName, newEnvRow, normalizeMemory, rowsOf, sendableRows } from './settingsText';

describe('environment rows', () => {
  const rows = rowsOf([
    { name: 'TZ', value: 'UTC', secret: false, masked: false },
    { name: 'DB_PASSWORD', value: '', secret: true, masked: true, ref: 'DB_PASSWORD' },
    { name: 'API_TOKEN', value: '', secret: true, masked: true },
  ]);

  it('keeps a masked secret untouched and sends plain values as typed', () => {
    expect(envChangesOf(rows)).toEqual([{ name: 'TZ', value: 'UTC' }, { name: 'DB_PASSWORD', keep: true }, { name: 'API_TOKEN', keep: true }]);
  });

  it('replaces or generates a secret only when asked', () => {
    const edited = rows.map((r) => (r.name === 'DB_PASSWORD' ? { ...r, mode: 'replace' as const, value: 'new' } : r.name === 'API_TOKEN' ? { ...r, mode: 'generate' as const } : r));
    expect(envChangesOf(edited)).toEqual([{ name: 'TZ', value: 'UTC' }, { name: 'DB_PASSWORD', value: 'new' }, { name: 'API_TOKEN', generate: true }]);
  });

  it('drops rows without a name and treats a new secret-looking name as a secret', () => {
    const added = [...rows, { ...newEnvRow(), name: 'ADMIN_SECRET', value: 'x' }, newEnvRow(), { ...newEnvRow(), name: 'FLAG', value: '1' }];
    const changes = envChangesOf(added);
    expect(changes.slice(3)).toEqual([{ name: 'ADMIN_SECRET', value: 'x' }, { name: 'FLAG', value: '1' }]);
    expect(isSecretName('DB_PASSWORD_FILE')).toBe(false);
    expect(isSecretName('session_salt')).toBe(true);
  });
});

describe('rows still being typed', () => {
  it('keeps an existing secret whose Replace is empty and leaves out new rows without a name or a secret value', () => {
    const rows = [
      ...rowsOf([{ name: 'DB_PASSWORD', value: '', secret: true, masked: true }]).map((r) => ({ ...r, mode: 'replace' as const })),
      { ...newEnvRow(), name: 'NEW_TOKEN' },
      newEnvRow(),
      { ...newEnvRow(), name: 'FLAG', value: '1' },
    ];
    expect(envChangesOf(sendableRows(rows))).toEqual([{ name: 'DB_PASSWORD', keep: true }, { name: 'FLAG', value: '1' }]);
  });
});

describe('other rows', () => {
  it('waits for a container port and both sides of a folder', () => {
    expect(completePorts([{ host: '8080', container: '80', proto: 'tcp' }, { host: '9000', container: ' ', proto: 'udp' }])).toEqual([{ host: '8080', container: '80', proto: 'tcp', ip: undefined }]);
    expect(completeFolders([{ source: '/a', target: '/b', readOnly: false, kind: 'bind' }, { source: '', target: '/c', readOnly: false, kind: 'bind' }])).toHaveLength(1);
  });

  it('writes memory sizes the way the file wants', () => {
    expect(normalizeMemory('512M')).toBe('512m');
    expect(normalizeMemory(' 2 GB ')).toBe('2g');
    expect(normalizeMemory('1.5g')).toBe('1.5g');
    expect(normalizeMemory('')).toBe('');
  });
});
