<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { createClient, ApiError } from '../../lib/api/client';
  import { seedFromQuery } from '../../lib/api/seed';

  /**
   * Start an entry session and go straight to it. The saved-entry actions come through here, so the new session opens
   * what she asked for as soon as the socket says hello: `?reopen=<entry>` for Edit, the same with `&mode=new` for Log
   * again, and `&revision=<n>` for Restore as draft. A doorway (Harbor) opens `/new` with its work metadata seed, and
   * only the seed's own seven keys travel; nothing she wrote ever comes in the query (S24.4).
   */
  const client = createClient();
  const reopen = page.url.searchParams.get('reopen') ?? '';
  const mode = page.url.searchParams.get('mode') ?? '';
  const revision = page.url.searchParams.get('revision') ?? '';
  const parsedSeed = seedFromQuery(page.url.search);
  let problem = $state('');

  $effect(() => {
    let cancelled = false;
    void (async () => {
      if (parsedSeed.problem) {
        problem = parsedSeed.problem;
        return;
      }
      try {
        const session = await client.createSession(
          parsedSeed.seed ? { kind: 'entry', seed: parsedSeed.seed } : { kind: 'entry' },
        );
        if (cancelled) return;
        const parts: string[] = [];
        if (reopen) parts.push(`reopen=${encodeURIComponent(reopen)}`);
        if (mode) parts.push(`mode=${encodeURIComponent(mode)}`);
        if (revision) parts.push(`revision=${encodeURIComponent(revision)}`);
        const query = parts.length > 0 ? `?${parts.join('&')}` : '';
        // resolve() builds the path and the base; the one-shot query is added to it.
        // eslint-disable-next-line svelte/no-navigation-without-resolve
        await goto(resolve('/s/[id]', { id: session.id }) + query, { replaceState: true });
      } catch (error) {
        if (cancelled) return;
        problem = error instanceof ApiError ? error.copy : 'Sepia could not start a session.';
      }
    })();
    return () => {
      cancelled = true;
    };
  });
</script>

<svelte:head>
  <title>New entry · Sepia</title>
</svelte:head>

<main>
  <p>Starting a new entry.</p>
  {#if problem}
    <p class="problem" role="alert">{problem}</p>
    <a href={resolve('/')}>Back to the library</a>
  {/if}
</main>

<style>
  main {
    min-height: calc(100dvh - var(--nav-h, 0px));
    display: grid;
    place-content: center;
    gap: 0.75rem;
    padding: 2rem;
    text-align: center;
  }
  p {
    margin: 0;
    color: var(--text-2);
  }
  .problem {
    color: var(--danger);
  }
  a {
    color: var(--text-2);
  }
</style>
