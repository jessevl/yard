/**
 * @file AuditPage.test.tsx
 * @description The audit log asks the server for the chosen filters, and an entry shows its detail line by line.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { AuditEntry } from '@/api';
import { useAuditStore } from '@/stores/auditStore';
import { AuditPage } from './AuditPage';
import { AuditPanel } from './AuditPanel';

const entry: AuditEntry = { id: 'a1', created: '2026-10-22T10:00:00Z', actor: 'system', actorName: null, action: 'disks.setup', target: 'Data_1', ip: '127.0.0.1', detail: { device: '/dev/sdb', empty: '' } };

describe('AuditPage', () => {
  beforeEach(() => {
    useAuditStore.setState({ items: [], next: null, loaded: false, filter: {}, error: null });
    vi.spyOn(api, 'listAudit').mockResolvedValue({ items: [entry], next: null });
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [], found: [], systemHidden: 0 } as never);
  });

  it('sends the area and the target text to the server', async () => {
    render(<AuditPage />);
    await screen.findByText('Data_1');
    fireEvent.change(screen.getByLabelText('Area'), { target: { value: 'disks' } });
    await waitFor(() => expect(api.listAudit).toHaveBeenLastCalledWith({ limit: 50, area: 'disks' }));
    fireEvent.change(screen.getByLabelText('Target contains'), { target: { value: 'data' } });
    fireEvent.click(screen.getByRole('button', { name: 'Filter' }));
    await waitFor(() => expect(api.listAudit).toHaveBeenLastCalledWith({ limit: 50, area: 'disks', target: 'data' }));
    expect(screen.getByRole('button', { name: 'Clear filters' })).toBeTruthy();
  });

  it('shows an entry with its detail, minus the empty values', () => {
    render(<AuditPanel entry={entry} />);
    expect(screen.getByText('/dev/sdb')).toBeTruthy();
    expect(screen.queryByText('empty')).toBeNull();
    expect(screen.getByText('Yard (system)')).toBeTruthy();
  });
});
