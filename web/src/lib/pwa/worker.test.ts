import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

/**
 * Issue 96: the worker's wiring, pinned at the source.
 *
 * The worker entry is excluded from the app's tsconfig (SvelteKit builds it as its own project), and its two
 * halves are a source-level fact as much as a behaviour: the precache list is the build's own manifest, the
 * cache is named for the build's digest, and the only write to a cache is the package's install `addAll`.
 * Everything the worker decides is a Vitest case in `policy.test.ts`.
 */

const worker = readFileSync(new URL('../../service-worker/index.ts', import.meta.url), 'utf8');
const viteConfig = readFileSync(new URL('../../../vite.config.ts', import.meta.url), 'utf8');

describe('the service worker source', () => {
  it('hands the build manifest and the digest to the house factory', () => {
    expect(worker).toMatch(/from '\$app\/manifest'/);
    expect(worker).toMatch(/from '\$app\/env'/);
    expect(worker).toContain('shellWorker({');
  });

  it('writes to a cache only through the factory, never in the app\u2019s own code', () => {
    // `cache.put` in a fetch handler is how a worker starts caching data; the package only writes the
    // build's own files at install, which is what the e2e cache dump checks from the other side.
    expect(worker).not.toMatch(/\.put\(/);
    expect(worker).not.toMatch(/caches\.open\(/);
    expect(worker).not.toMatch(/caches\.delete\(/);
  });

  it('keys the cache by the house digest of the build\u2019s sources', () => {
    // Without the content digest a release that only touches the shell ships a byte-identical worker, and a
    // source-only release would leave _app/version.json reporting the old app version.
    expect(viteConfig).toMatch(/buildRevision\(webRoot\)/);
    expect(viteConfig).toMatch(/version: \{ name: buildRevision\(webRoot\) \}/);
  });
});
