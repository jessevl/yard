/**
 * @file SessionsPage.test.tsx
 * @description The Sessions list marks a session started on the public sign-in name as "From the internet", and only that one.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useSessionsStore } from '@/stores/sessionsStore';
import { SessionsPage } from './SessionsPage';

const base = { ip: '203.0.113.9', userAgent: 'Mozilla/5.0', created: '2026-12-02T10:00:00Z', lastSeen: '2026-12-02T10:00:00Z', expires: '2026-12-09T10:00:00Z', current: false };

describe('SessionsPage', () => {
  it('marks sessions from the internet', () => {
    useSessionsStore.setState({
      loaded: true,
      load: vi.fn().mockResolvedValue(undefined),
      sessions: [
        { ...base, id: 'a', gate: true },
        { ...base, id: 'b', gate: false, ip: '192.168.1.5' },
      ],
    });
    render(<SessionsPage />);
    expect(screen.getByTestId('session-a')).toHaveTextContent('From the internet');
    expect(screen.getByTestId('session-b')).not.toHaveTextContent('From the internet');
  });
});
