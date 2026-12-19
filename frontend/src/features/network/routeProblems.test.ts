/**
 * @file routeProblems.test.ts
 * @description The plain-words help for a route's problem: no network address explains itself and offers the app and the editor, a stopped container says to start the app, a missing container says to pick another, and other sentences get no extra help.
 */
import { describe, expect, it } from 'vitest';
import { routeProblemHelp } from './routeProblems';

describe('routeProblemHelp', () => {
  it('explains a container without a network address and offers the fixes', () => {
    const help = routeProblemHelp('immich-server-1 has no network address', { app: 'immich' });
    expect(help?.text).toContain('immich-server-1 is not on a Docker network');
    expect(help?.text).toContain('Compose tab');
    expect(help?.actions).toEqual(['app', 'edit']);
    expect(routeProblemHelp('x has no network address', { app: '' })?.actions).toEqual(['edit']);
  });
  it('says to start a stopped app and to pick another container for a missing one', () => {
    expect(routeProblemHelp('immich-server-1 is not running', { app: 'immich' })?.actions).toEqual(['app']);
    expect(routeProblemHelp('no container named ghost', { app: '' })?.actions).toEqual(['edit']);
  });
  it('has nothing to add for other problems', () => {
    expect(routeProblemHelp('the proxy refused the route', { app: 'immich' })).toBeNull();
  });
});
