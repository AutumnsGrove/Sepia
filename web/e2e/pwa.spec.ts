import { expect, test, type Page } from '@playwright/test';

/**
 * Issue 96: the shell worker, proved in a real browser.
 *
 * The Vitest cases in `src/lib/pwa` pin the decisions; here the Cache API does the talking. The happy route is a
 * Home Screen launch with the network off: the shell paints and the app boots. The bad route is that nothing of
 * hers is ever in a cache. The sad route is that with the network off, a data request fails rather than being
 * answered from some stale copy.
 */

interface CacheDump {
  name: string;
  keys: string[];
}

async function cachesIn(page: Page): Promise<CacheDump[]> {
  return page.evaluate(async () => {
    const names = await caches.keys();
    return Promise.all(
      names.map(async (name) => {
        const cache = await caches.open(name);
        const requests = await cache.keys();
        return { name, keys: requests.map((r) => new URL(r.url).pathname) };
      }),
    );
  });
}

/** Waits until the worker has installed, claimed the page and filled its cache. */
async function workerInCharge(page: Page): Promise<void> {
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
    if (!navigator.serviceWorker.controller) {
      await new Promise<void>((resolve) => {
        navigator.serviceWorker.addEventListener('controllerchange', () => resolve(), {
          once: true,
        });
      });
    }
  });
}

const DATA_PATHS = [
  /^\/api(\/|$)/,
  /^\/healthz$/,
  /^\/ws(\/|$)/,
  /^\/covers(\/|$)/,
  /^\/media(\/|$)/,
];

test('precaches the shell, paints offline, and never caches her data', async ({
  page,
  context,
}) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Sepia' })).toBeVisible();
  await workerInCharge(page);

  // The app talks to its data while online. None of it may land in a cache.
  await page.evaluate(async () => {
    await fetch('/api/version');
    await fetch('/healthz');
  });

  const dump = await cachesIn(page);
  const shell = dump.find((cache) => cache.name.startsWith('sepia-shell-'));
  expect(shell, 'a cache named for the build').toBeTruthy();
  expect(shell!.keys).toContain('/');
  expect(shell!.keys.some((key) => key.startsWith('/_app/immutable/'))).toBe(true);
  expect(shell!.keys).toContain('/manifest.webmanifest');
  expect(shell!.keys).not.toContain('/_app/version.json');

  for (const cache of dump) {
    for (const key of cache.keys) {
      for (const pattern of DATA_PATHS) {
        expect(pattern.test(key), `${key} is in ${cache.name}`).toBe(false);
      }
    }
  }

  // The Home Screen launch with no network: the shell paints and the app boots.
  await context.setOffline(true);
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Sepia' })).toBeVisible();

  // The screen says it could not read the library rather than showing data from a cache.
  await expect(page.getByRole('alert')).toContainText('Sepia could not read your library.');

  // And a data request with no network fails instead of being answered from a cache.
  const answer = await page.evaluate(async () => {
    try {
      const res = await fetch('/api/version');
      return `answered ${res.status}`;
    } catch {
      return 'failed';
    }
  });
  expect(answer).toBe('failed');

  // Back online for the next test's sake.
  await context.setOffline(false);
});

test('a route that was never opened paints from the cached shell', async ({ page, context }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Sepia' })).toBeVisible();
  await workerInCharge(page);

  await context.setOffline(true);
  // A cold launch on a deep route: the server is never asked for this URL, the shell is.
  await page.goto('/library');
  await expect(page.getByRole('heading', { level: 1, name: 'Library' })).toBeVisible();
  await context.setOffline(false);
});
