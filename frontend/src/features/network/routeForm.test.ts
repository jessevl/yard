/**
 * @file routeForm.test.ts
 * @description The route form's rules: what the server is sent, and when a route may go public.
 */
import { describe, expect, it } from 'vitest';
import { alwaysLocked, emptyForm, formProblem, fullHost, isLocalName, publicCheck, publicNameProblem, suggestPublicName, toInput } from './routeForm';

describe('route form', () => {
  it('sends a trimmed, lower-case name and the confirmations', () => {
    const input = toInput({ ...emptyForm(), host: ' Photos.LOCAL ', target: ' immich-server:2283 ', adminBlocked: true });
    expect(input).toMatchObject({ host: 'photos.local', target: 'immich-server:2283', home: true, checklist: { appLogin: false, adminBlocked: true } });
  });

  it('always sends home and tailnet on (there are no switches), and a new route has the lock on', () => {
    expect(emptyForm().forwardAuth).toBe(true);
    expect(toInput({ ...emptyForm(), host: 'a', target: 'a:80' })).toMatchObject({ home: true, tailnet: true, forwardAuth: true });
  });

  it('keeps Yard sign-in on a public app, suite or not (the gate decides)', () => {
    const base = { ...emptyForm(), host: 'vault.example.net', target: 'v:80', public: true, forwardAuth: true };
    expect(toInput(base).forwardAuth).toBe(true);
    expect(toInput({ ...base, app: 'harbour' }).forwardAuth).toBe(true);
    expect(alwaysLocked({ app: 'drift' })).toBe(true);
    expect(alwaysLocked({ app: 'jellyfin' })).toBe(false);
  });

  it('needs a name and a target', () => {
    expect(formProblem(emptyForm())).toMatch(/name/);
    expect(formProblem({ ...emptyForm(), host: 'a.local' })).toMatch(/where it goes/);
    expect(formProblem({ ...emptyForm(), host: 'a.local', target: 'a:80' })).toBe('');
  });

  it('refuses a .local name for public', () => {
    const form = { ...emptyForm(), host: 'vault.local', target: 'v:80', public: true, appLogin: true, adminBlocked: true };
    expect(formProblem(form)).toMatch(/\.local/);
  });

  it('lets a public route through only after both confirmations; Yard sign-in is a guard only while the gate is on', () => {
    const base = { ...emptyForm(), host: 'vault.example.net', target: 'v:80', public: true, forwardAuth: false };
    expect(formProblem(base)).toMatch(/own login/);
    expect(formProblem({ ...base, appLogin: true })).toMatch(/admin pages/);
    expect(formProblem({ ...base, appLogin: true, adminBlocked: true })).toBe('');
    expect(formProblem({ ...base, forwardAuth: true, adminBlocked: true })).toMatch(/Turn on Sign in from the internet/);
    expect(formProblem({ ...base, forwardAuth: true, adminBlocked: true }, undefined, true)).toBe('');
    expect(formProblem({ ...base, forwardAuth: true }, undefined, true)).toMatch(/admin pages/);
  });

  it('always lists rate limiting as unavailable for a route not saved yet', () => {
    const items = publicCheck(emptyForm()).items;
    expect(items.find((item) => item.id === 'rateLimit')?.state).toBe('unavailable');
    expect(items.filter((item) => item.required).map((item) => item.id)).toEqual(['appLogin', 'adminBlocked']);
  });
});

describe('route name', () => {
  it('a bare prefix is a home name ending in .local', () => {
    expect(fullHost(' Photos ')).toBe('photos.local');
    expect(isLocalName('photos')).toBe(true);
    expect(toInput({ ...emptyForm(), host: 'notes', target: 'notes:80' }).host).toBe('notes.local');
  });

  it('a name with a dot is kept as is', () => {
    expect(fullHost('vault.example.net')).toBe('vault.example.net');
    expect(fullHost('photos.local')).toBe('photos.local');
    expect(isLocalName('vault.example.net')).toBe(false);
  });
});

describe('public name', () => {
  it('guesses the name on the domain already used for the internet, else the home domain’s parent', () => {
    const none = { publicHosts: [], gateHost: '', homeDomain: '' };
    expect(suggestPublicName({ host: 'jellyfin.local' }, none)).toBe('');
    expect(suggestPublicName({ host: 'jellyfin.local' }, { ...none, homeDomain: 'home.example.net' })).toBe('jellyfin.example.net');
    expect(suggestPublicName({ host: 'jellyfin.local' }, { ...none, gateHost: 'signin.other.org', homeDomain: 'home.example.net' })).toBe('jellyfin.other.org');
    expect(suggestPublicName({ host: 'books.example.net' }, none)).toBe('books.example.net');
  });

  it('refuses a short name, a .local name and a name under the home domain', () => {
    expect(publicNameProblem('photos', '')).toMatch(/full name/);
    expect(publicNameProblem('photos.local', '')).toMatch(/\.local/);
    expect(publicNameProblem('photos.home.example.net', 'home.example.net')).toMatch(/home and your tailnet/);
    expect(publicNameProblem('photos.example.net', 'home.example.net')).toBe('');
  });
});
