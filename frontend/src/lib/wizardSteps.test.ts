import { describe, expect, it } from 'vitest';
import { browserTimezones, doneDetail, footerText, firstOpenStep, hostnameFor, validHostname } from './wizardSteps';

const all = (status: 'todo' | 'done' | 'skipped') => ({ name: status, disks: status, bring: status, reach: status, backups: status, app: status });

describe('firstOpenStep', () => {
  it('starts at the name on a fresh box', () => {
    expect(firstOpenStep(all('todo'))).toBe('name');
  });
  it('resumes at the first step still to do, skipped steps included as dealt with', () => {
    expect(firstOpenStep({ ...all('todo'), name: 'done', disks: 'skipped' })).toBe('bring');
  });
  it('is null when every step was done or skipped', () => {
    expect(firstOpenStep({ ...all('done'), app: 'skipped' })).toBeNull();
  });
});

describe('hostnameFor', () => {
  it('makes a DNS label from a typed name', () => {
    expect(hostnameFor('Orchard')).toBe('orchard');
    expect(hostnameFor('Jelle’s Orchard Box')).toBe('jelles-orchard-box');
    expect(hostnameFor('  Café  Noir ')).toBe('cafe-noir');
    expect(hostnameFor('---')).toBe('');
  });
  it('stays within one label of 63 characters without a trailing hyphen', () => {
    const name = hostnameFor(`${'a'.repeat(62)} b`);
    expect(name.length).toBeLessThanOrEqual(63);
    expect(name.endsWith('-')).toBe(false);
  });
  it('only produces names the server accepts', () => {
    for (const name of ['Orchard', 'My NAS 2', 'a.b']) expect(validHostname(hostnameFor(name))).toBe(true);
  });
});

describe('validHostname', () => {
  it('matches the server rule', () => {
    expect(validHostname('nas-2')).toBe(true);
    for (const bad of ['', '-x', 'x-', 'a.b', 'Orchard', 'a b']) expect(validHostname(bad)).toBe(false);
  });
});

describe('browserTimezones', () => {
  it('lists the browser zone first and always has UTC', () => {
    const { zones, own } = browserTimezones();
    expect(zones[0]).toBe(own);
    expect(zones).toContain('UTC');
  });
});

describe('doneDetail and footerText', () => {
  it('says what finished steps chose', () => {
    const ctx = { hostname: 'orchard', timezone: 'Europe/Amsterdam', user: 'jelle' };
    expect(doneDetail('name', ctx)).toBe('orchard · Amsterdam');
    expect(doneDetail('name', { ...ctx, timezone: 'America/New_York' })).toBe('orchard · New York');
    expect(doneDetail('name', { ...ctx, timezone: 'UTC' })).toBe('orchard');
    expect(doneDetail('name', { ...ctx, hostname: '' })).toBeNull();
    expect(doneDetail('account', ctx)).toBe('jelle, with 2FA');
    expect(doneDetail('account', { ...ctx, user: '' })).toBeNull();
    expect(doneDetail('disks', ctx)).toBeNull();
  });

  it('adds Docker and OS only once signed in', () => {
    const health = { version: '0.1.1', docker: '28.4.0', os: 'Debian GNU/Linux 12' };
    expect(footerText(health, false)).toBe('Yard 0.1.1');
    expect(footerText(health, true)).toBe('Yard 0.1.1 · running as the yard container on Docker 28.4.0, Debian GNU/Linux 12');
    expect(footerText({ version: '0.1.1' }, true)).toBe('Yard 0.1.1');
  });
});
