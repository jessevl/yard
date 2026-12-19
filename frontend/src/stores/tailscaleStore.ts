/**
 * @file tailscaleStore.ts
 * @description Tailscale on the host: its status and devices, the install job (followed by reading it until it ends), the sign-in link and sign-out. While the box waits for a sign-in, the status is re-read so the screen moves on by itself once the person finished in the browser.
 * Used by: the Remote access tab of the Network screen.
 */
import { create } from 'zustand';
import { getJob, getTailscale, getTailscaleCert, installTailscale, isFinished, loginTailscale, logoutTailscale, requestErrorMessage, type Job, type TailscaleStatus } from '@/api';

const JOB_POLL_MS = 1500;
const LOGIN_POLL_MS = 4000;

interface TailscaleState {
  status: TailscaleStatus | null;
  /** The sign-in address Yard got from `tailscale up`; kept apart because the status only has it while the box waits. */
  authURL: string;
  job: Job | null;
  busy: boolean;
  error: string | null;
  load: () => Promise<void>;
  install: () => Promise<void>;
  signIn: () => Promise<void>;
  signOut: () => Promise<void>;
  getCertificate: () => Promise<void>;
  /** Re-reads the status while a sign-in is pending; returns the function that stops it. */
  watchSignIn: () => () => void;
}

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export const useTailscaleStore = create<TailscaleState>()((set, get) => ({
  status: null,
  authURL: '',
  job: null,
  busy: false,
  error: null,

  load: async () => {
    try {
      const status = await getTailscale();
      set({ status, authURL: status.state === 'NeedsLogin' ? status.authURL || get().authURL : '' });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read Tailscale.') });
    }
  },

  install: async () => {
    set({ busy: true, error: null, job: null });
    let failure: string | null = null;
    try {
      const id = await installTailscale();
      let job = await getJob(id);
      set({ job });
      while (!isFinished(job)) {
        await wait(JOB_POLL_MS);
        job = await getJob(id);
        set({ job });
      }
      if (job.status !== 'succeeded') failure = job.error || `The install ${job.status}.`;
    } catch (error) {
      failure = requestErrorMessage(error, 'Yard could not install Tailscale.');
    } finally {
      set({ busy: false });
    }
    // Read the status first: a load clears the error, and the failure must outlive it.
    await get().load();
    if (failure) set({ error: failure });
  },

  signIn: async () => {
    set({ busy: true, error: null });
    try {
      const answer = await loginTailscale();
      set({ authURL: answer.authURL });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not start the sign-in.') });
    } finally {
      set({ busy: false });
    }
    await get().load();
  },

  signOut: async () => {
    set({ busy: true, error: null });
    try {
      await logoutTailscale();
      set({ authURL: '' });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not sign out of Tailscale.') });
    } finally {
      set({ busy: false });
    }
    await get().load();
  },

  getCertificate: async () => {
    set({ busy: true, error: null });
    try {
      await getTailscaleCert();
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not get the certificate.') });
    } finally {
      set({ busy: false });
    }
    await get().load();
  },

  watchSignIn: () => {
    const timer = setInterval(() => void get().load(), LOGIN_POLL_MS);
    return () => clearInterval(timer);
  },
}));
