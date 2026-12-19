/**
 * @file newAppMode.test.ts
 * @description New app opens the single-container form for a first app and then the way the person added their last one.
 */
import { beforeEach, describe, expect, it } from 'vitest';
import { rememberedMode, rememberMode } from './newAppMode';

describe('how New app opens', () => {
  beforeEach(() => localStorage.clear());
  it('starts with the single-container form', () => {
    expect(rememberedMode()).toBe('container');
  });
  it('remembers the last choice', () => {
    rememberMode('compose');
    expect(rememberedMode()).toBe('compose');
    rememberMode('container');
    expect(rememberedMode()).toBe('container');
  });
});
