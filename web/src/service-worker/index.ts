/**
 * The shell worker (Sepia issue 96, `homelab/docs/project-start.md` 2.16).
 *
 * Its whole job is the one thing a Home Screen launch needs: the build's own files are precached at install and
 * the shell is served cache-first, so the app paints without a network round trip. Everything about her data is
 * left alone: `/api`, `/healthz`, the socket and covers are never answered from a cache, and nothing outside the
 * precache list is ever stored.
 *
 * The cache is named after the build's version, so a release installs a new cache, takes over and drops the
 * builds before the previous one, and the app's "new version available" reload lands on the new shell. The
 * previous build's cache is kept: a page still open on it asks for its own hashed chunks, which this build's
 * cache does not hold.
 */
import { assets, immutable, prerendered } from '$app/manifest';
import { version } from '$app/env';
import {
  cacheName,
  fallbackCaches,
  planRequest,
  precacheURLs,
  staleCaches,
  type Plan,
  type RequestFacts,
} from '../lib/pwa/policy';

declare const self: ServiceWorkerGlobalScope;

// The app is served at the root (paths.base is unset: the Go server owns the origin), so the manifest's paths,
// which are relative to the base, are the URL's path with a slash in front.
const SHELL = '/';
const CACHE = cacheName(version);
const PRECACHED = new Set(
  precacheURLs(SHELL, {
    immutable: immutable.map(({ path }) => `/${path}`),
    assets: assets.map(({ path }) => `/${path}`),
    prerendered: prerendered.map(({ path }) => `/${path}`),
  }),
);

self.addEventListener('install', (event) => {
  event.waitUntil(
    (async () => {
      const cache = await caches.open(CACHE);
      // addAll is atomic: if one file fails the install fails and the previous build stays in charge, rather
      // than a half-cached shell painting a patchwork of two releases.
      await cache.addAll([...PRECACHED]);
      await self.skipWaiting();
    })(),
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const names = await caches.keys();
      await Promise.all(staleCaches(names, CACHE).map((name) => caches.delete(name)));
      await self.clients.claim();
    })(),
  );
});

self.addEventListener('fetch', (event) => {
  const request = event.request;
  const url = new URL(request.url);
  const facts: RequestFacts = {
    method: request.method,
    mode: request.mode,
    origin: url.origin,
    pathname: url.pathname,
  };
  const plan = planRequest(facts, { selfOrigin: self.location.origin, precached: PRECACHED });
  if (plan === 'network') return;
  event.respondWith(fromCache(plan, request));
});

async function fromCache(plan: Plan, request: Request): Promise<Response> {
  const key = plan === 'shell' ? SHELL : request;
  // The shell was stored under the one URL it was fetched from; every route of the app is that document.
  // ignoreVary because the server sets Vary: Accept-Encoding and a string key has no headers to compare.
  if (plan !== 'previous') {
    const cache = await caches.open(CACHE);
    const cached = await cache.match(key, { ignoreVary: true });
    if (cached) return cached;
  }
  // The previous build's cache is still here for pages that are still open on it: their lazy route imports
  // name chunks this build does not have.
  for (const name of fallbackCaches(await caches.keys(), CACHE)) {
    const older = await caches.open(name);
    const old = await older.match(key, { ignoreVary: true });
    if (old) return old;
  }
  // Not in any cache is the sad route: the network is asked, and the reply is not stored. Only install writes.
  return fetch(request);
}
