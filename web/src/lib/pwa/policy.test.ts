import { describe, expect, it } from 'vitest';
import { shellConformance } from '@autumnsgrove/shell/conformance';
import { CACHE_PREFIX, policy } from './policy';

/**
 * Issue 96: the shell worker's policy, pinned.
 *
 * The rule itself lives in the house package (`@autumnsgrove/shell`), and its conformance kit is that rule as
 * cases: the shell is precached and served cache-first, a data path is never answered from a cache, and a
 * previous build's cache is kept for pages still open on it. What is Sepia's alone stays pinned here: the
 * cache prefix and the list of paths that carry her content.
 */
describe('the shell cache', () => {
  for (const { name, fn } of shellConformance(policy)) it(name, fn);

  it('names her data: the API, the socket, the health check, covers and media', () => {
    expect(policy.cachePrefix).toBe(CACHE_PREFIX);
    expect([...policy.dataPaths].sort()).toEqual(['/api', '/covers', '/healthz', '/media', '/ws']);
  });
});
