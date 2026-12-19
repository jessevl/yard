/**
 * @file UnmanagedBanner.test.tsx
 * @description "Not managed by Yard" speaks plainly: a compose app says where its file is, a hand-started container says why it cannot be adopted and offers to recreate it as a new app, filled from its image and ports.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { takePrefill } from '@/stores/composeStore';

const push = vi.fn();
vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ history: { push } }) }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));

import { UnmanagedBanner } from './UnmanagedBanner';

function app(patch: Partial<App>): App {
  return { slug: 'watchtower', name: 'watchtower', managed: false, kind: 'container', adoptable: false, state: 'running', containers: [{ ports: [{ private: 8080, public: 8081, proto: 'tcp' }] } as App['containers'][number]], healthy: 1, usage: null, version: '1', image: 'containrrr/watchtower:1.7', hostNetwork: false, gpu: false, icon: { initials: 'W', hue: 'blue' }, ...patch };
}

beforeEach(() => push.mockClear());

describe('UnmanagedBanner', () => {
  it('says where a compose app was set up and how a hand-started one was', () => {
    render(<UnmanagedBanner apps={[app({ slug: 'p', name: 'portainer', kind: 'compose', adoptable: true, workingDir: '/opt/portainer' }), app({})]} />);
    expect(screen.getByText(/Set up from a file in \/opt\/portainer/)).toBeInTheDocument();
    expect(screen.getByText(/Started by hand/)).toBeInTheDocument();
    expect(screen.getByText(/Yard can only take over apps set up from a compose file/)).toBeInTheDocument();
  });

  it('recreates a container that cannot be adopted as a new app, from its image and ports', () => {
    render(<UnmanagedBanner apps={[app({})]} />);
    fireEvent.click(screen.getByRole('button', { name: 'Recreate watchtower as a new app' }));
    expect(push).toHaveBeenCalledWith('/apps/new?mode=container');
    const draft = takePrefill();
    expect(draft?.name).toBe('watchtower');
    expect(draft?.form.image).toBe('containrrr/watchtower:1.7');
    expect(draft?.form.ports).toEqual([{ host: 8081, container: 8080, proto: 'tcp' }]);
  });
});
