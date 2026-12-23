// Sepia's half of the shell cache rule (homelab docs/project-start.md §2.16, Sepia issue 96): its cache prefix
// and the paths that always carry her content. Everything else — the precache list, the fetch decision, the
// build key, the worker itself — is the house package, `@autumnsgrove/shell`, and `policy.test.ts` runs that
// package's conformance kit against this policy, so every app is held to the same cases.
//
// The data paths are Sepia's own: the API, the health check, the socket, covers and media. They are refused
// here even if a later change puts one of them in a build list, so nothing of hers is ever stored or answered
// from a cache. Offline reads of seen data are a separate decision that has not been made (docs/slices/
// S20-parked.md).
//
// The conformance kit is deliberately NOT imported here: the worker entry imports this file, and the kit is
// test code — importing it here would ship it inside service-worker.js.

import type { Policy } from '@autumnsgrove/shell';

/** The prefix every shell cache carries, so a release can find and delete the caches it no longer owns. */
export const CACHE_PREFIX = 'sepia-shell-';

export const policy: Policy = {
  cachePrefix: CACHE_PREFIX,
  dataPaths: ['/api', '/ws', '/healthz', '/covers', '/media'],
};
