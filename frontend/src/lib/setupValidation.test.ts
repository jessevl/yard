/**
 * @file setupValidation.test.ts
 * @description The setup form's own checks: Linux-safe lowercase names, the 10-character password typed twice, the 6-digit code, and the key in groups.
 */
import { describe, expect, it } from 'vitest';
import { groupSecret, nameError, normalizeCode, normalizeName, validateAccount } from './setupValidation';

const good = { name: 'jelle', email: 'jelle@example.com', password: 'correct horse', confirm: 'correct horse', code: '123456' };

describe('validateAccount', () => {
  it('accepts a good account', () => {
    expect(validateAccount(good)).toEqual({});
  });

  it('names every problem by field', () => {
    const errors = validateAccount({ name: '1abc', email: 'nope', password: 'short', confirm: 'other', code: '12a' });
    expect(Object.keys(errors).sort()).toEqual(['code', 'confirm', 'email', 'name', 'password']);
    expect(errors.password).toBe('Use at least 10 characters.');
  });

  it('wants 10 characters or more', () => {
    expect(validateAccount({ ...good, password: '123456789', confirm: '123456789' }).password).toBeDefined();
    expect(validateAccount({ ...good, password: '1234567890', confirm: '1234567890' }).password).toBeUndefined();
  });
});

describe('names', () => {
  it('keeps names lowercase, as Linux user names are', () => {
    expect(normalizeName('  Jelle ')).toBe('jelle');
  });

  it.each([
    ['', 'Enter a name.'],
    ['9lives', 'Use lowercase letters, digits, - and _, starting with a letter.'],
    ['has space', 'Use lowercase letters, digits, - and _, starting with a letter.'],
    ['a'.repeat(33), 'Use lowercase letters, digits, - and _, starting with a letter.'],
    ['root', 'That name belongs to the system. Pick another.'],
    ['systemd-x', 'That name belongs to the system. Pick another.'],
  ])('refuses %j', (name, message) => {
    expect(nameError(name)).toBe(message);
  });

  it.each(['jelle', '_svc', 'a-b_c9'])('accepts %j', (name) => {
    expect(nameError(name)).toBeUndefined();
  });
});

describe('codes and keys', () => {
  it('keeps the digits of a pasted code', () => {
    expect(normalizeCode('123 456')).toBe('123456');
    expect(normalizeCode('1234567')).toBe('123456');
  });

  it('groups the key by four', () => {
    expect(groupSecret('ABCDEFGHIJ')).toEqual(['ABCD', 'EFGH', 'IJ']);
  });
});
