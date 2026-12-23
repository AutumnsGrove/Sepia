/**
 * What the service worker does with one request, as pure functions.
 *
 * The worker itself is a thin shell over the Cache API and these decisions; every branch lives here so it is a
 * Vitest case rather than something only a phone can prove. The two halves the house rule asks to pin are both
 * here: the shell cache holds the build's own output and no more, and a data request is never answered from a
 * cache (`homelab/docs/project-start.md` 2.16, Sepia issue 96).
 */

/** The prefix every shell cache carries, so a release can find and delete the caches it no longer owns. */
export const CACHE_PREFIX = 'sepia-shell-';

/** One cache per build: a new version name means a new cache, and older ones are dropped on activate. */
export function cacheName(version: string): string {
  return `${CACHE_PREFIX}${version}`;
}

/**
 * Cache names this build's activation should delete.
 *
 * The newest previous build's cache is kept, not deleted: a page still open from the build before this one
 * lazily imports its own hashed chunks, and those files are not in this build's cache — deleting the old cache
 * out from under it turns that import into a 404 until the page reloads. `keys` is in creation order
 * (CacheStorage guarantees it), so the last other shell cache is the previous build's and anything older than
 * that is dropped. `fallbackCaches` is what serves those old chunks.
 */
export function staleCaches(keys: readonly string[], current: string): string[] {
  const ours = keys.filter((key) => key !== current && key.startsWith(CACHE_PREFIX));
  return ours.slice(0, Math.max(0, ours.length - 1));
}

/** The other shell caches a miss may be answered from: the previous build's, newest first. */
export function fallbackCaches(keys: readonly string[], current: string): string[] {
  return keys.filter((key) => key !== current && key.startsWith(CACHE_PREFIX)).reverse();
}

/**
 * The URLs the worker precaches: the shell document and every file the build wrote. The version file the client
 * polls is not here on purpose: caching it would hide a release from "new version available".
 */
export function precacheURLs(
  shell: string,
  build: { immutable: string[]; assets: string[]; prerendered: string[] },
): string[] {
  const urls = new Set<string>([shell, ...build.immutable, ...build.assets, ...build.prerendered]);
  return [...urls].sort();
}

/**
 * Paths that carry her content, her library's media or the service's state. They are never stored and never
 * answered from a cache: the shell is the only thing this worker knows, and offline reads of data are a separate
 * decision that has not been made (`docs/slices/S20-parked.md`).
 */
export function isDataPath(pathname: string): boolean {
  return (
    pathname === '/api' ||
    pathname.startsWith('/api/') ||
    pathname === '/healthz' ||
    pathname === '/ws' ||
    pathname.startsWith('/ws/') ||
    pathname === '/covers' ||
    pathname.startsWith('/covers/') ||
    pathname === '/media' ||
    pathname.startsWith('/media/')
  );
}

export interface RequestFacts {
  method: string;
  /** `Request.mode`: a navigation is how a Home Screen launch and a reload arrive. */
  mode: string;
  origin: string;
  pathname: string;
}

/**
 * `shell`: answer with the cached shell document, cache first. `precache`: a file the build wrote, cache first.
 * `previous`: a content-hashed chunk this build does not list — a page still open on the previous build asking
 * for its own file — so the worker looks in the kept previous cache and sends it to the network only if it is
 * not there. `network`: leave the request alone; the browser sends it and nothing stores the reply.
 */
export type Plan = 'shell' | 'precache' | 'previous' | 'network';

/** Where the build's content-hashed files live, so a path here that is not in this build's list is an old chunk. */
export const IMMUTABLE_PREFIX = '/_app/immutable/';

export function planRequest(
  facts: RequestFacts,
  context: { selfOrigin: string; precached: ReadonlySet<string> },
): Plan {
  // A state-changing request, a WebSocket upgrade, another origin or anything about her data is none of the
  // worker's business: it never calls respondWith, so the browser goes straight to the network.
  if (facts.method !== 'GET') return 'network';
  if (facts.origin !== context.selfOrigin) return 'network';
  if (isDataPath(facts.pathname)) return 'network';

  // Every route of the app is the one shell document, so a navigation paints from the cache without a round
  // trip, and offline it paints the last build the phone saw rather than an error.
  if (facts.mode === 'navigate') return 'shell';

  if (context.precached.has(facts.pathname)) return 'precache';
  // Not in this build, but under the hashed-asset prefix: a chunk the previous build wrote, which a page that
  // is still open on that build will ask for.
  if (facts.pathname.startsWith(IMMUTABLE_PREFIX)) return 'previous';
  return 'network';
}
