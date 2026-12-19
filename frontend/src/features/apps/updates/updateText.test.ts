/**
 * @file updateText.test.ts
 * @description The words of updates and History: what a check found, the plain outcome of every run result (a rollback says the old images are back), who started a run, and the route-or-port choice for "Reachable at".
 */
import { describe, expect, it } from 'vitest';
import type { AppRoute, Container, ImageUpdate, Port } from '@/api';
import { primaryRoute, reachOf, routeUrl } from './routeText';
import { actorText, changeLines, describeImage, digestLine, imageTag, jobOutcome, majorOffer, outcomeOf, policyText, runStatus, shortDigest, updateHeadline } from './updateText';

function container(ports: Port[]): Container {
  return { ports } as unknown as Container;
}

function image(patch: Partial<ImageUpdate> = {}): ImageUpdate {
  return { service: 'web', image: 'ghcr.io/x/web:v1.2.3', available: false, newer: {}, ...patch };
}

function route(patch: Partial<AppRoute> = {}): AppRoute {
  return { id: 'r1', host: 'photos.local', app: 'immich', target: 'immich:2283', home: true, tailnet: false, public: false, problem: '', ...patch };
}

describe('update text', () => {
  it('reads tags and digests', () => {
    expect(imageTag('ghcr.io/x/web:v1.2.3')).toBe('v1.2.3');
    expect(imageTag('localhost:5000/web')).toBe('latest');
    expect(imageTag('web@sha256:abc')).toBe('');
    expect(shortDigest('sha256:0123456789abcdef')).toBe('0123456789ab');
  });

  it('describes what a check found, errors and skips before updates', () => {
    expect(describeImage(image({ available: true, current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb' }))).toMatchObject({ title: 'Update available', tone: 'info', detail: expect.stringContaining('aaaaaaaaaaaa → bbbbbbbbbbbb') });
    expect(describeImage(image({ error: 'The registry needs a sign-in for this image.' }))).toMatchObject({ title: 'Could not check', tone: 'warn' });
    expect(describeImage(image({ skipped: 'built on this machine' }))).toMatchObject({ title: 'Not checked', detail: 'Built on this machine.' });
    expect(describeImage(image())).toMatchObject({ title: 'Up to date', tone: 'ok' });
  });

  it('headlines a version move and offers a major only when it was not skipped', () => {
    const move = image({ image: 'ghcr.io/jessevl/drift:0.2.0', available: true, target: '0.4.15', major: '1.0.0', newer: { minor: '0.4.15', major: '1.0.0' } });
    expect(updateHeadline(move)).toBe('0.2.0 → 0.4.15');
    expect(describeImage(move)).toMatchObject({ title: 'Update available', detail: expect.stringContaining('0.2.0 → 0.4.15') });
    expect(digestLine(move)).toBe('ghcr.io/jessevl/drift:0.2.0');
    expect(majorOffer(move)).toBe('1.0.0');
    expect(majorOffer({ ...move, majorSkipped: true })).toBe('');
    expect(describeImage({ ...move, available: false, skippedVersion: true })).toMatchObject({ title: 'Skipped', detail: expect.stringContaining('0.4.15') });
  });

  it('explains each policy, patch with its limits', () => {
    expect(policyText('ask')).toContain('until you press Update now');
    expect(policyText('patch')).toMatch(/two version numbers/);
    expect(policyText('off')).toContain('does not check');
  });

  it('says plainly how every run ended', () => {
    expect(outcomeOf('updated')).toMatchObject({ tone: 'ok', title: 'Updated' });
    expect(outcomeOf('rolled_back', 'web stayed unhealthy')).toMatchObject({ tone: 'warn', title: 'Rolled back', detail: expect.stringMatching(/put the old images back.*web stayed unhealthy/) });
    expect(outcomeOf('rollback_failed').tone).toBe('bad');
    expect(outcomeOf('restored').tone).toBe('ok');
    expect(outcomeOf('failed').detail).toContain('put the app back as it was');
    expect(jobOutcome('update', 'failed', 'pull failed')).toMatchObject({ tone: 'bad', detail: 'pull failed' });
    expect(jobOutcome('rollback', 'succeeded', '').title).toBe('Restored');
  });

  it('gives every result an icon and a word', () => {
    for (const result of ['updated', 'rolled_back', 'rollback_failed', 'restored', 'failed'] as const) {
      const status = runStatus(result);
      expect(status.label).not.toBe('');
      expect(status.icon).not.toBe('dot');
    }
  });

  it('names who started a run', () => {
    expect(actorText('schedule:updates', 'me')).toBe('Nightly schedule');
    expect(actorText('user:me', 'me')).toBe('You');
    expect(actorText('user:other', 'me')).toBe('Another admin');
  });
});

describe('reachable at', () => {
  it('prefers route names and falls back to the port only without a route', () => {
    const app = { webPort: 2283, containers: [container([{ private: 2283, public: 2283, proto: 'tcp' }])] };
    expect(reachOf(app, undefined)).toMatchObject({ port: 2283, home: [] });
    expect(reachOf(app, [])).toMatchObject({ port: 2283 });
    const reach = reachOf(app, [route(), route({ id: 'r2', host: 'photos.ts', home: false, tailnet: true })]);
    expect(reach.port).toBeNull();
    expect(reach.home.map((r) => r.host)).toEqual(['photos.local']);
    expect(reach.tailnet.map((r) => r.host)).toEqual(['photos.ts']);
    expect(reachOf({ webPort: undefined, containers: [] }, [])).toMatchObject({ port: null });
  });

  it('offers no port that only loopback can reach', () => {
    const local = { webPort: 3011, containers: [container([{ private: 3011, public: 3011, proto: 'tcp', loopback: true }])] };
    expect(reachOf(local, [])).toMatchObject({ port: null });
  });

  it('opens the home name first', () => {
    expect(primaryRoute([route({ id: 'a', host: 'a.example.com', home: false, public: true }), route()])?.host).toBe('photos.local');
    expect(primaryRoute([])).toBeNull();
    expect(routeUrl(route())).toBe('https://photos.local');
  });
});

describe('the headline of an update', () => {
  const image = (patch: Partial<ImageUpdate>): ImageUpdate => ({ service: 'app', image: 'ghcr.io/o/app:latest', current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb', available: true, newer: {}, ...patch });
  it('is the two versions when the images say them, digests only in the details line', () => {
    expect(updateHeadline(image({ currentVersion: '2.4.1', latestVersion: '2.5.0' }))).toBe('2.4.1 → 2.5.0');
    expect(digestLine(image({}))).toBe('ghcr.io/o/app:latest · aaaaaaaaaaaa → bbbbbbbbbbbb');
  });
  it('takes the running version from a version tag when the image has no label', () => {
    expect(updateHeadline(image({ image: 'ghcr.io/o/app:v1.2.3', latestVersion: 'v1.2.4' }))).toBe('v1.2.3 → v1.2.4');
  });
  it('says a new build of the tag when no version is known', () => {
    expect(updateHeadline(image({}))).toBe('Newer build of latest');
    expect(updateHeadline(image({ image: 'ghcr.io/o/app:v1.2.3' }))).toBe('Newer build of v1.2.3');
    expect(updateHeadline(image({ image: 'ghcr.io/o/app:2.4', latestBuilt: '2026-11-03T10:00:00Z' }))).toBe('Newer build of 2.4 (published 3 Nov)');
  });
});

describe('changeLines', () => {
  const ref = (service: string, image: string, imageId: string) => ({ service, image, imageId, digest: '' });
  it('lists only the services that changed and folds the rest', () => {
    const { changed, unchanged } = changeLines({
      from: [ref('web', 'x/web:v1.0.0', 'sha256:aaaaaaaaaaaa'), ref('redis', 'x/redis:8', 'sha256:bbbbbbbbbbbb'), ref('db', 'x/db:14', 'sha256:cccccccccccc')],
      to: [ref('web', 'x/web:v1.0.1', 'sha256:dddddddddddd'), ref('redis', 'x/redis:8', 'sha256:eeeeeeeeeeee'), ref('db', 'x/db:14', 'sha256:cccccccccccc')],
    });
    expect(changed).toEqual([
      { service: 'web', from: 'v1.0.0', to: 'v1.0.1', sameTag: false },
      { service: 'redis', from: '8', to: '8', sameTag: true },
    ]);
    expect(unchanged).toBe(1);
  });
});
