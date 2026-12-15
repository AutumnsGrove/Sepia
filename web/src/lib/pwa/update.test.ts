import { describe, expect, it } from 'vitest';
import { reloadOnNewWorker, type WorkerControl } from './update';

/** A stand-in for `navigator.serviceWorker`: it only has to hold listeners and fire one event. */
function fakeWorker(controller: unknown | null): WorkerControl & { fire(): void } {
  const listeners = new Set<() => void>();
  return {
    controller,
    addEventListener(_type, listener) {
      listeners.add(listener);
    },
    removeEventListener(_type, listener) {
      listeners.delete(listener);
    },
    fire() {
      for (const listener of [...listeners]) listener();
    },
  };
}

describe('reloading onto a new worker', () => {
  it('reloads once when a new worker takes over a page that had one', () => {
    const worker = fakeWorker({});
    let reloads = 0;
    reloadOnNewWorker(worker, () => {
      reloads += 1;
    });
    worker.fire();
    expect(reloads).toBe(1);
  });

  it('does not reload a second time for a controllerchange it already answered', () => {
    const worker = fakeWorker({});
    let reloads = 0;
    reloadOnNewWorker(worker, () => {
      reloads += 1;
    });
    worker.fire();
    worker.fire();
    expect(reloads).toBe(1);
  });

  it('does not reload on the first install, which claims a page that never had a worker', () => {
    const worker = fakeWorker(null);
    let reloads = 0;
    reloadOnNewWorker(worker, () => {
      reloads += 1;
    });
    worker.fire();
    expect(reloads).toBe(0);
  });

  it('does nothing at all where there is no service worker to watch', () => {
    const stop = reloadOnNewWorker(null, () => {
      throw new Error('reloaded without a worker');
    });
    expect(stop).not.toThrow();
    stop();
  });

  it('stops watching when the caller lets go', () => {
    const worker = fakeWorker({});
    let reloads = 0;
    const stop = reloadOnNewWorker(worker, () => {
      reloads += 1;
    });
    stop();
    worker.fire();
    expect(reloads).toBe(0);
  });
});
