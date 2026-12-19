/**
 * @file suiteForm.test.ts
 * @description The suite install answers: each missing or malformed answer is named, a good set passes.
 */
import { describe, expect, it } from 'vitest';
import { suiteFormProblem } from './suiteForm';

const good = { householdName: 'The Bakkers', adminName: 'Jelle', email: 'jelle@example.com' };

describe('suiteFormProblem', () => {
  it('accepts a complete set', () => expect(suiteFormProblem(good)).toBeNull());
  it('names what is missing', () => {
    expect(suiteFormProblem({ ...good, householdName: ' ' })).toMatch(/household/);
    expect(suiteFormProblem({ ...good, adminName: '' })).toMatch(/admin a name/);
    expect(suiteFormProblem({ ...good, email: 'jelle' })).toMatch(/e-mail/);
    expect(suiteFormProblem({ ...good, householdName: 'x'.repeat(81) })).toMatch(/household/);
  });
});
