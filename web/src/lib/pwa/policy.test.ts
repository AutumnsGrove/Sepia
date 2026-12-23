import { describe, expect, it } from 'vitest';
import {
  CACHE_PREFIX,
  cacheName,
  fallbackCaches,
  isDataPath,
  planRequest,
  precacheURLs,
  staleCaches,
  type RequestFacts,
} from './policy';

/**
 * Issue 96: the shell worker's two halves, pinned.
 *
 * The shell cache holds the build's own output and nothing else, and a request for her data is never answered
 * from a cache. The worker itself is the Cache API glue; every decision it makes is here, so the happy route
 * (a Home Screen launch paints from the cache), the bad route (`/api` and friends are never touched) and the
 * sad route (an unknown path is left to the network) are all real cases rather than something only a phone
 * could prove.
 */

const ORIGIN = 'https://lepotato.taild95077.ts.net:8893';
const SHELL = '/';

const PRECACHED = new Set(
  precacheURLs(SHELL, {
    immutable: ['/_app/immutable/entry/start.abc.js', '/_app/immutable/assets/0.abc.css'],
    assets: ['/manifest.webmanifest', '/fonts/lexend.woff2', '/favicon.svg'],
    prerendered: [],
  }),
);

function plan(facts: Partial<RequestFacts>): string {
  return planRequest(
    { method: 'GET', mode: 'cors', origin: ORIGIN, pathname: '/', ...facts },
    { selfOrigin: ORIGIN, precached: PRECACHED },
  );
}

describe('the cache name', () => {
  it('carries the build version, so a release is a new cache', () => {
    expect(cacheName('1797210420168')).toBe(`${CACHE_PREFIX}1797210420168`);
    expect(cacheName('a')).not.toBe(cacheName('b'));
  });

  it('is recognisable by its prefix alone, so activate can find the old ones', () => {
    expect(cacheName('x').startsWith(CACHE_PREFIX)).toBe(true);
  });

  it('keeps the previous shell for pages still open on the old build, and drops older ones', () => {
    // caches.keys() is in creation order, so the last other shell cache is the previous build's.
    const current = cacheName('new');
    const previous = cacheName('previous');
    const oldest = cacheName('oldest');
    expect(staleCaches([oldest, previous, current, 'another-app-cache'], current)).toEqual([
      oldest,
    ]);
  });

  it('answers a miss from the previous shell, never from a foreign cache', () => {
    expect(
      fallbackCaches(
        ['other-app-cache', cacheName('previous'), cacheName('new')],
        cacheName('new'),
      ),
    ).toEqual([cacheName('previous')]);
  });
});

describe('the precache list', () => {
  const urls = precacheURLs(SHELL, {
    immutable: ['/_app/immutable/entry/start.abc.js', '/_app/immutable/chunks/a.js'],
    assets: ['/manifest.webmanifest', '/fonts/lexend.woff2'],
    prerendered: [],
  });

  it('starts with the shell and holds every file the build wrote', () => {
    expect(urls).toContain(SHELL);
    expect(urls).toContain('/_app/immutable/entry/start.abc.js');
    expect(urls).toContain('/_app/immutable/chunks/a.js');
    expect(urls).toContain('/manifest.webmanifest');
    expect(urls).toContain('/fonts/lexend.woff2');
  });

  it('holds nothing from her data, the health check or the socket', () => {
    for (const url of urls) {
      expect(isDataPath(url), url).toBe(false);
    }
  });

  it('leaves the version file the client polls out, so a release is never hidden', () => {
    // Caching _app/version.json would freeze "new version available": the page compares what it polls against
    // the build it was loaded from.
    expect(urls).not.toContain('/_app/version.json');
  });

  it('names each file once, even when two lists overlap', () => {
    const twice = precacheURLs(SHELL, {
      immutable: ['/a.js'],
      assets: ['/a.js'],
      prerendered: ['/a.js'],
    });
    expect(twice.filter((u) => u === '/a.js')).toHaveLength(1);
  });
});

describe('data paths', () => {
  it('covers the API, the health check, the socket, covers and media', () => {
    const data = [
      '/api',
      '/api/version',
      '/api/entries/abc/revisions',
      '/healthz',
      '/ws',
      '/ws/sessions/abc',
      '/covers',
      '/covers/abc',
      '/media',
      '/media/abc',
    ];
    for (const path of data) {
      expect(isDataPath(path), path).toBe(true);
    }
  });

  it('does not swallow routes that merely start with the same letters', () => {
    for (const path of ['/', '/apiary', '/healthzz', '/wsx', '/coversheet', '/mediaeval']) {
      expect(isDataPath(path), path).toBe(false);
    }
  });
});

describe('a request the worker plans for', () => {
  it('serves the shell cache-first for a navigation, whatever the route', () => {
    // A Home Screen launch and a reload are navigations; every route of this app is the one shell document.
    expect(plan({ mode: 'navigate', pathname: '/' })).toBe('shell');
    expect(plan({ mode: 'navigate', pathname: '/library' })).toBe('shell');
    expect(plan({ mode: 'navigate', pathname: '/entry/abc-123' })).toBe('shell');
  });

  it('serves a file the build wrote cache-first', () => {
    expect(plan({ pathname: '/_app/immutable/entry/start.abc.js' })).toBe('precache');
    expect(plan({ pathname: '/manifest.webmanifest' })).toBe('precache');
    expect(plan({ pathname: '/fonts/lexend.woff2' })).toBe('precache');
  });

  it('sends a hashed chunk this build does not list to the previous cache', () => {
    // A page still open on the previous build asks for its own chunk, which the new build no longer lists —
    // answering it with 'network' is what made the kept previous cache unreachable.
    expect(plan({ pathname: '/_app/immutable/chunks/old-build.js' })).toBe('previous');
    expect(plan({ pathname: '/_app/immutable/chunks/old-build.js', method: 'POST' })).toBe(
      'network',
    );
  });

  it('never touches her data, not even a navigation to an API path', () => {
    expect(plan({ pathname: '/api/version' })).toBe('network');
    expect(plan({ mode: 'navigate', pathname: '/api/version' })).toBe('network');
    expect(plan({ pathname: '/api/entries' })).toBe('network');
    expect(plan({ pathname: '/healthz' })).toBe('network');
    expect(plan({ pathname: '/ws/sessions/abc' })).toBe('network');
    expect(plan({ pathname: '/covers/abc' })).toBe('network');
    expect(plan({ pathname: '/media/abc' })).toBe('network');
  });

  it('leaves a state-changing request alone, even to a precached URL', () => {
    expect(plan({ method: 'POST', pathname: '/api/entries' })).toBe('network');
    expect(plan({ method: 'POST', pathname: '/manifest.webmanifest' })).toBe('network');
    expect(plan({ method: 'DELETE', pathname: '/' })).toBe('network');
  });

  it('leaves another origin alone', () => {
    expect(plan({ origin: 'https://evil.example', pathname: '/' })).toBe('network');
    expect(plan({ origin: 'https://evil.example', mode: 'navigate', pathname: '/' })).toBe(
      'network',
    );
  });

  it('leaves the version poll and the worker script itself to the network', () => {
    expect(plan({ pathname: '/_app/version.json' })).toBe('network');
    expect(plan({ pathname: '/service-worker.js' })).toBe('network');
  });

  it('leaves a path it has never heard of to the network rather than inventing an answer', () => {
    expect(plan({ pathname: '/some-unknown-file.js' })).toBe('network');
    expect(plan({ pathname: '/screenshots/one.png' })).toBe('network');
  });
});
