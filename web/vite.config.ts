import { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import { defineConfig } from 'vitest/config';
import { buildRevision } from '@autumnsgrove/shell/node';
import { fileURLToPath } from 'node:url';

const webRoot = fileURLToPath(new URL('.', import.meta.url));

// SvelteKit 3 configures the app from here rather than from svelte.config.js.
export default defineConfig(async () => ({
  plugins: [
    await sveltekit({
      // SvelteKit 3 removed the built-in `$lib`. The replacements are a deprecated `alias` option or Node
      // subpath imports that svelte-check's TypeScript does not resolve here, so the app imports from
      // `src/lib` by relative path and this config stays free of a warning on every sync.
      adapter: adapter({
        pages: 'build',
        assets: 'build',
        fallback: 'index.html',
        // Precompressed at build time: the binary carries the .br and .gz copies, so the server never
        // spends CPU compressing a file that has not changed (docs/STANDARDS.md 7).
        precompress: true,
      }),
      // Pinned to the house digest of the build's sources (src/, static/, config and lockfile), so two builds
      // from the same source are byte-identical, the cache turns over exactly when the build changes, and
      // SvelteKit's _app/version.json moves on a source-only release too. Kit's default is a timestamp.
      version: { name: buildRevision(webRoot) },
      csp: {
        // Hash mode: SvelteKit adds a hash for every inline script it emits, so the app runs no inline
        // script and loads nothing from a third-party origin.
        mode: 'hash',
        directives: {
          'default-src': ['self'],
          'script-src': ['self'],
          'style-src': ['self', 'unsafe-inline'],
          'img-src': ['self', 'data:'],
          'font-src': ['self'],
          'connect-src': ['self', 'ws:', 'wss:'],
          'base-uri': ['self'],
          'form-action': ['self'],
          'frame-ancestors': ['none'],
          'object-src': ['none'],
        },
      },
    }),
  ],
  test: {
    include: ['src/**/*.test.ts'],
    environment: 'node',
  },
}));
