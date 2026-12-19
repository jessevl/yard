/**
 * @file AttentionStrip.test.tsx
 * @description The things that need you: a row per alert with its status word, its sentence and its own action; Review when an alert has no better target.
 */
import { render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it, vi } from 'vitest';
import type { Alert } from '@/api';
import { alertAction } from './alertAction';
import { AttentionStrip } from './AttentionStrip';

vi.mock('@frameer/shell/AppLink', () => ({
  AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

const alert = (over: Partial<Alert>): Alert => ({
  id: 'a',
  rule: 'x',
  key: 'k',
  level: 'watch',
  title: 'Title',
  detail: 'Detail',
  link: '',
  opened: '',
  resolved: '',
  notified: '',
  acked: '',
  ackedBy: '',
  ...over,
});

describe('alertAction', () => {
  it('opens the logs of a failing container, shows the disk for a disk and falls back to Review', () => {
    expect(alertAction(alert({ rule: 'container_unhealthy', link: '/apps/paperless' }))).toEqual({ href: '/logs?app=paperless', label: 'Open logs' });
    expect(alertAction(alert({ rule: 'smart', link: '/storage' }))).toEqual({ href: '/storage', label: 'See the disk' });
    expect(alertAction(alert({ rule: 'update', link: '/host' }))).toEqual({ href: '/host', label: 'Review' });
    expect(alertAction(alert({ link: '' }))).toEqual({ href: '/alerts', label: 'Review' });
  });
});

describe('AttentionStrip', () => {
  it('lists each alert with a status word, its sentence and its action', () => {
    render(
      <AttentionStrip
        alerts={[
          alert({ id: '1', level: 'failed', title: 'Paperless restarting', rule: 'container_unhealthy', link: '/apps/paperless' }),
          alert({ id: '2', title: 'data2 remapped', link: '/storage' }),
        ]}
      />,
    );
    expect(screen.getByText('2 things need you')).toBeInTheDocument();
    expect(screen.getByText('Failed')).toBeInTheDocument();
    expect(screen.getByText('Check')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open logs: Paperless restarting' })).toHaveAttribute('href', '/logs?app=paperless');
    expect(screen.getByRole('link', { name: 'See the disk: data2 remapped' })).toHaveAttribute('href', '/storage');
  });

  it('shows nothing without alerts', () => {
    const { container } = render(<AttentionStrip alerts={[]} />);
    expect(container).toBeEmptyDOMElement();
  });
});

describe('backup alerts', () => {
  it('lead to Backups with a clear label', () => {
    expect(alertAction(alert({ rule: 'backup_failed', link: '/backups' }))).toEqual({ href: '/backups', label: 'Fix the backup' });
    expect(alertAction(alert({ rule: 'backup_missed', link: '/backups' }))).toEqual({ href: '/backups', label: 'See the backup' });
  });
});
