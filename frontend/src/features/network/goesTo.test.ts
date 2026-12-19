/**
 * @file goesTo.test.ts
 * @description The places a route can go: each TCP port of an app's containers as container:port, the web port first and marked; a stored target is matched back to its app.
 */
import { describe, expect, it } from 'vitest';
import type { App } from '@/api';
import { findOption, optionsOf } from './goesTo';

const app = { slug: 'sonarr', name: 'Sonarr', webPort: 8989, containers: [{ name: 'sonarr', ports: [{ private: 9898, proto: 'tcp' }, { private: 8989, public: 8989, proto: 'tcp' }, { private: 53, proto: 'udp' }, { private: 8989, proto: 'tcp' }] }] } as unknown as App;

describe('goesTo', () => {
  it('lists TCP ports once each, the web port first', () => {
    expect(optionsOf(app)).toEqual([
      { target: 'sonarr:8989', port: 8989, web: true },
      { target: 'sonarr:9898', port: 9898, web: false },
    ]);
  });

  it('finds the app of a stored target', () => {
    expect(findOption([app], 'sonarr:9898')?.app.slug).toBe('sonarr');
    expect(findOption([app], 'other:1')).toBeNull();
  });
});
