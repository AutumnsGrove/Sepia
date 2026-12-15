/**
 * Reloading onto a new build's shell.
 *
 * A release ships a new worker, the new worker claims the page, and the page is still painting the previous
 * build's shell out of the previous cache. One reload onto the new worker's shell is what makes the release
 * visible without her closing the installed app. The first install also claims a page that had no worker: that
 * is not an update, and reloading there would throw away whatever she was typing.
 */

/** The slice of `navigator.serviceWorker` this needs, so a test can pass a fake. */
export interface WorkerControl {
  readonly controller: unknown | null;
  addEventListener(type: 'controllerchange', listener: () => void): void;
  removeEventListener(type: 'controllerchange', listener: () => void): void;
}

/** Returns the function that stops watching. */
export function reloadOnNewWorker(container: WorkerControl | null, reload: () => void): () => void {
  if (!container) return () => {};
  const hadController = container.controller !== null;
  let reloaded = false;
  const onChange = () => {
    if (!hadController || reloaded) return;
    reloaded = true;
    reload();
  };
  container.addEventListener('controllerchange', onChange);
  return () => container.removeEventListener('controllerchange', onChange);
}
