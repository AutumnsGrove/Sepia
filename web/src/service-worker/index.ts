/**
 * The shell worker (Sepia issue 96, `homelab/docs/project-start.md` §2.16).
 *
 * Its whole job is the one thing a Home Screen launch needs: the build's own files are precached at install and
 * the shell is served cache-first, so the app paints without a network round trip. Everything about her data is
 * left alone: `/api`, `/healthz`, the socket, covers and media are never answered from a cache.
 *
 * All of that is the house package now — the precache list, the cache-first decision, the kept previous build
 * (a page still open on it asks for its own hashed chunks) and the install/activate/fetch wiring live in
 * `@autumnsgrove/shell`. What stays here is the kit 3 imports, which hand over this build's file lists, the
 * prerendered pages and the build's digest (vite.config.ts makes `version` the content digest of app.html and
 * static/, so a release that only touches those still turns the cache over).
 */
import { version } from '$app/env';
import { assets, immutable, prerendered } from '$app/manifest';
import { shellWorker } from '@autumnsgrove/shell';
import { policy } from '../lib/pwa/policy';

// The package takes the hashed build files and the static ones; a prerendered page is a static file too.
shellWorker({ ...policy, version, immutable, assets: [...assets, ...prerendered] });
