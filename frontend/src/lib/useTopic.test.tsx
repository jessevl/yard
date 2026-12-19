/**
 * @file useTopic.test.tsx
 * @description Realtime follows the screen: a component subscribes on mount and unsubscribes on unmount, moves when its topic changes, and the API wrapper unsubscribes even when the screen left before the subscription finished starting.
 */
import { act, render } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import { pb, subscribeTopic } from '@/api';
import { useTopic } from './useTopic';

function Probe({ topic, onMessage }: { topic: string | null; onMessage: (data: unknown) => void }) {
  useTopic(topic, onMessage);
  return null;
}

type Handler = (data: unknown) => void;
let handlers: Map<string, Handler>;
let offs: Map<string, Mock<() => Promise<void>>>;
let resolvers: (() => void)[];

beforeEach(() => {
  handlers = new Map();
  offs = new Map();
  resolvers = [];
  vi.spyOn(pb.realtime, 'subscribe').mockImplementation((topic: string, handler: Handler) => {
    handlers.set(topic, handler);
    const off = vi.fn(() => Promise.resolve());
    offs.set(topic, off);
    return new Promise((resolve) => resolvers.push(() => resolve(off)));
  });
});

const settle = async () => {
  await act(async () => {
    resolvers.splice(0).forEach((resolve) => resolve());
    await Promise.resolve();
  });
};

describe('useTopic', () => {
  it('subscribes on mount, delivers messages and unsubscribes on unmount', async () => {
    const onMessage = vi.fn();
    const view = render(<Probe topic="metrics/host" onMessage={onMessage} />);
    await settle();
    expect(pb.realtime.subscribe).toHaveBeenCalledWith('metrics/host', expect.any(Function));
    act(() => handlers.get('metrics/host')?.({ cpu: 18 }));
    expect(onMessage).toHaveBeenCalledWith({ cpu: 18 });
    view.unmount();
    expect(offs.get('metrics/host')).toHaveBeenCalledTimes(1);
  });

  it('moves to a new topic and subscribes to nothing for null', async () => {
    const view = render(<Probe topic="apps/immich" onMessage={() => undefined} />);
    await settle();
    view.rerender(<Probe topic="apps/jellyfin" onMessage={() => undefined} />);
    await settle();
    expect(offs.get('apps/immich')).toHaveBeenCalledTimes(1);
    view.rerender(<Probe topic={null} onMessage={() => undefined} />);
    expect(offs.get('apps/jellyfin')).toHaveBeenCalledTimes(1);
    expect(pb.realtime.subscribe).toHaveBeenCalledTimes(2);
  });

  it('unsubscribes a subscription that resolves after the screen left, and drops its late messages', async () => {
    const onMessage = vi.fn();
    const off = subscribeTopic('alerts', onMessage);
    off();
    await settle();
    expect(offs.get('alerts')).toHaveBeenCalledTimes(1);
    handlers.get('alerts')?.({ action: 'opened' });
    expect(onMessage).not.toHaveBeenCalled();
  });
});
