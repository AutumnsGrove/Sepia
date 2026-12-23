import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

/**
 * Issue 96: the worker's shell, pinned at the source.
 *
 * The worker entry is excluded from the app's tsconfig (SvelteKit builds it as its own project), and its two
 * halves are a source-level fact as much as a behaviour: the precache list is the build's own manifest, the
 * cache is named for the build's version, and the only write to a cache is the install's `addAll`. Everything
 * else the worker decides is a Vitest case in `policy.test.ts`.
 */

const worker = readFileSync(new URL('../../service-worker/index.ts', import.meta.url), 'utf8');

describe('the service worker source', () => {
  it('precaches the build manifest, not a hand-kept list of files', () => {
    expect(worker).toMatch(/from '\$app\/manifest'/);
    expect(worker).toContain('precacheURLs(');
  });

  it('names its cache after the build version, so a release replaces the cache', () => {
    expect(worker).toMatch(/from '\$app\/env'/);
    expect(worker).toContain('cacheName(version)');
  });

  it('writes to a cache only at install, with the precache list', () => {
    // `cache.put` in a fetch handler is how a worker starts caching data. Only install writes, and only the
    // build's own files, which is what the e2e cache dump checks from the other side.
    expect(worker).not.toMatch(/\.put\(/);
    expect(worker).not.toMatch(/caches\.open\([^)]*\)\.then/);
    expect(worker.match(/addAll\(/g)).toHaveLength(1);
  });

  it('deletes only the caches older than the previous build', () => {
    expect(worker).toContain('caches.delete(');
    expect(worker).toContain('staleCaches(');
  });

  it('answers a miss from the previous build before the network', () => {
    expect(worker).toContain('fallbackCaches(');
  });

  it('asks the policy what to do with a request rather than deciding inline', () => {
    expect(worker).toContain('planRequest(');
  });
});
