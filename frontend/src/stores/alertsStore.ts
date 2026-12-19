/**
 * @file alertsStore.ts
 * @description Alerts: the attention strip (open and not acknowledged, failed first, then newest), the open and resolved lists of the Alerts page, and Acknowledge. Each `alerts` realtime message moves the alert between them, so a new problem shows within the 2 s the plan asks for.
 * Used by: the Overview's attention strip, the Alerts page and the phone's attention list.
 */
import { create } from 'zustand';
import { ackAlert, getAttention, listAlertRules, listAlerts, requestErrorMessage, saveAlertRules, type Alert, type AlertEvent, type AlertRule, type AlertRuleEdit } from '@/api';

interface AlertsState {
  attention: Alert[];
  /** The attention list has been read once (so the Overview can wait for it instead of shifting when it arrives). */
  attentionLoaded: boolean;
  open: Alert[];
  resolved: Alert[];
  rules: AlertRule[];
  loaded: boolean;
  error: string | null;
  loadRules: () => Promise<void>;
  saveRule: (edit: AlertRuleEdit) => Promise<boolean>;
  loadAttention: () => Promise<void>;
  loadAll: () => Promise<void>;
  applyEvent: (event: AlertEvent) => void;
  acknowledge: (id: string) => Promise<void>;
}

const newestFirst = (a: Alert, b: Alert) => b.opened.localeCompare(a.opened);

/** The attention order: failed before watch, then newest first. */
export function attentionOrder(a: Alert, b: Alert): number {
  if (a.level !== b.level) return a.level === 'failed' ? -1 : 1;
  return newestFirst(a, b);
}

function upsert(list: readonly Alert[], alert: Alert, order: (a: Alert, b: Alert) => number): Alert[] {
  return [...list.filter((a) => a.id !== alert.id), alert].sort(order);
}

const without = (list: readonly Alert[], id: string) => list.filter((a) => a.id !== id);

/** Where an alert belongs after a change. */
export function placeAlert(state: Pick<AlertsState, 'attention' | 'open' | 'resolved'>, alert: Alert): Pick<AlertsState, 'attention' | 'open' | 'resolved'> {
  if (alert.resolved) {
    return { attention: without(state.attention, alert.id), open: without(state.open, alert.id), resolved: upsert(state.resolved, alert, (a, b) => b.resolved.localeCompare(a.resolved)) };
  }
  return {
    attention: alert.acked ? without(state.attention, alert.id) : upsert(state.attention, alert, attentionOrder),
    open: upsert(state.open, alert, newestFirst),
    resolved: without(state.resolved, alert.id),
  };
}

export const useAlertsStore = create<AlertsState>()((set, get) => ({
  attention: [],
  attentionLoaded: false,
  open: [],
  resolved: [],
  rules: [],
  loaded: false,
  error: null,

  loadRules: async () => {
    try {
      set({ rules: await listAlertRules() });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the alert rules.') });
    }
  },

  saveRule: async (edit) => {
    try {
      set({ rules: await saveAlertRules([edit]), error: null });
      return true;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not save the rule.') });
      return false;
    }
  },

  loadAttention: async () => {
    try {
      set({ attention: await getAttention(), attentionLoaded: true, error: null });
    } catch (error) {
      set({ attentionLoaded: true, error: requestErrorMessage(error, 'Yard could not read its alerts.') });
    }
  },

  loadAll: async () => {
    try {
      const [open, resolved, attention] = await Promise.all([listAlerts('open', 200), listAlerts('resolved', 100), getAttention()]);
      set({ open, resolved, attention, loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read its alerts.') });
    }
  },

  applyEvent: (event) => {
    if (!event?.alert?.id) return;
    set(placeAlert(get(), event.alert));
  },

  acknowledge: async (id) => {
    try {
      set(placeAlert(get(), await ackAlert(id)));
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not acknowledge the alert.') });
      await get().loadAll();
    }
  },
}));
