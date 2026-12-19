/**
 * @file AlertsPage.test.tsx
 * @description The alert panel shows an alert's history, and the rule panel checks the numbers before it sends an edit and sends only the edit for its own rule.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { Alert, AlertRule } from '@/api';
import { useAlertsStore } from '@/stores/alertsStore';
import { AlertPanel } from './AlertPanel';
import { RulePanel } from './RulePanel';

const alert: Alert = { id: 'a1', rule: 'disk_usage', key: 'disk:sdb', level: 'failed', title: 'Data_1 is 92% full', detail: 'Only 8 GB left', link: '/storage', opened: '2026-10-22T10:00:00Z', resolved: '', notified: '', acked: '', ackedBy: '' };
const rule: AlertRule = { key: 'disk_usage', name: 'A disk is filling up', enabled: true, thresholds: { watchPercent: 80, failedPercent: 90 }, forSeconds: 0 };

beforeEach(() => {
  vi.restoreAllMocks();
  useAlertsStore.setState({ rules: [rule], error: null });
});

describe('alert panel', () => {
  it('names the rule that opened the alert and offers Acknowledge', () => {
    render(<AlertPanel alert={alert} />);
    expect(screen.getByText('A disk is filling up')).toBeTruthy();
    expect(screen.getByText('Not sent yet')).toBeTruthy();
    expect(screen.getByRole('button', { name: /Acknowledge/ })).toBeTruthy();
  });
});

describe('rule panel', () => {
  it('refuses a watch level at or above the failed level without a request', async () => {
    const save = vi.spyOn(api, 'saveAlertRules').mockResolvedValue([rule]);
    render(<RulePanel rule={rule} />);
    fireEvent.change(screen.getByLabelText('Watch at (% used)'), { target: { value: '95' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save rule' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/below the failed level/);
    expect(save).not.toHaveBeenCalled();
  });

  it('sends the edit for its own rule, with the duration in seconds', async () => {
    const save = vi.spyOn(api, 'saveAlertRules').mockResolvedValue([{ ...rule, enabled: false, forSeconds: 300 }]);
    render(<RulePanel rule={rule} />);
    fireEvent.click(screen.getByLabelText('This rule is on'));
    fireEvent.change(screen.getByLabelText('Condition holds for (minutes)'), { target: { value: '5' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save rule' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith([{ key: 'disk_usage', enabled: false, thresholds: { watchPercent: 80, failedPercent: 90 }, forSeconds: 300 }]));
    expect(useAlertsStore.getState().rules[0]?.enabled).toBe(false);
  });
});

describe('rule panel for a rule without numbers', () => {
  it('switches the waiting-for-a-disk rule off by its key', async () => {
    const waiting: AlertRule = { key: 'app_waiting', name: 'An app waits for a disk', enabled: true, thresholds: {}, forSeconds: 0 };
    const save = vi.spyOn(api, 'saveAlertRules').mockResolvedValue([{ ...waiting, enabled: false }]);
    useAlertsStore.setState({ rules: [waiting], error: null });
    render(<RulePanel rule={waiting} />);
    expect(screen.getByText('An app waits for a disk')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('This rule is on'));
    fireEvent.click(screen.getByRole('button', { name: 'Save rule' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith([{ key: 'app_waiting', enabled: false, thresholds: {}, forSeconds: 0 }]));
  });
});
