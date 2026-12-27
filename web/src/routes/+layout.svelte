<script lang="ts">
  import '../app.css';
  import { page } from '$app/state';
  import { createClient } from '../lib/api/client';
  import NavBar from '../lib/components/NavBar.svelte';
  import { showsNav } from '../lib/nav/places';
  import { draftsOf } from '../lib/state/lists';
  import { reloadOnNewWorker } from '../lib/pwa/update';

  let { children } = $props();

  /**
   * The shell around every screen: the page, and the bar that leads to the four places. The bar reserves its height
   * as `--nav-h`, which the full-height screens and the sticky composers read, so nothing hides behind it. The count on
   * Drafts is read again whenever she moves, because a draft is made and finished on the other screens.
   */
  const client = createClient();
  const shown = $derived(showsNav(page.url.pathname));

  let drafts = $state<number | null>(null);
  let latest = 0;

  async function refresh() {
    const ticket = ++latest;
    try {
      const sessions = await client.listSessions({ state: 'active', kind: 'entry', limit: 100 });
      if (ticket === latest) drafts = draftsOf(sessions.items).length;
    } catch {
      // The count is a nicety. A screen that cannot reach the service says so itself, and the bar keeps its last number.
    }
  }

  $effect(() => {
    if (!shown) return;
    // Read for the dependency: a new path is a reason to ask again.
    void page.url.pathname;
    void refresh();
  });

  // A release installs a new shell worker; when it takes control, reload once so the new shell paints rather
  // than the previous build's cache. The worker registration itself is SvelteKit's and lives in the shell.
  reloadOnNewWorker(
    typeof navigator !== 'undefined' && 'serviceWorker' in navigator
      ? navigator.serviceWorker
      : null,
    () => window.location.reload(),
  );
</script>

<div class={['app', shown && 'withnav']}>
  {@render children()}
</div>
{#if shown}
  <NavBar pathname={page.url.pathname} {drafts} />
{/if}

<style>
  .app.withnav {
    --nav-h: calc(3.5rem + 1px + env(safe-area-inset-bottom));
    padding-bottom: var(--nav-h);
  }
</style>
