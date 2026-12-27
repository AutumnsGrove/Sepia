<script lang="ts">
  import { House, Layers, Library, SlidersHorizontal } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import { activePlace, places, waitingHint } from '../nav/places';
  import { countText } from '../state/reading';

  /**
   * The way around: Home, Library, Drafts and Settings, always those four, always labelled, in every screen but the
   * gallery. It is the same bar on a review as on Home, so there is one place to go from anywhere and no screen can be a
   * dead end. It reads the path and the drafts count it is given and draws them; which screen belongs to which place
   * is `nav/places.ts`.
   */
  interface Props {
    pathname: string;
    /** Drafts waiting, or null while it is not known yet. */
    drafts: number | null;
  }
  let { pathname, drafts }: Props = $props();

  const active = $derived(activePlace(pathname));
  const icons = { home: House, library: Library, drafts: Layers, settings: SlidersHorizontal };
</script>

<nav class="bar" aria-label="Main">
  <div class="inner">
    {#each places as place (place.id)}
      {const Icon = $derived(icons[place.id])}
      <a
        class="place"
        href={resolve(place.path)}
        aria-current={active === place.id ? 'page' : undefined}
      >
        <span class="glyph">
          <Icon size={20} aria-hidden="true" />
          {#if place.id === 'drafts' && drafts !== null && drafts > 0}
            <span class="badge" aria-hidden="true">{countText(drafts)}</span>
          {/if}
        </span>
        <span class="word">
          {place.label}{#if place.id === 'drafts'}<span class="sr">{waitingHint(drafts)}</span>{/if}
        </span>
      </a>
    {/each}
  </div>
</nav>

<style>
  .bar {
    position: fixed;
    inset: auto 0 0 0;
    z-index: 5;
    background: var(--panel);
    border-top: 1px solid var(--line);
    padding-bottom: env(safe-area-inset-bottom);
  }
  .inner {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    max-width: 44rem;
    margin: 0 auto;
  }
  .place {
    display: grid;
    justify-items: center;
    align-content: center;
    gap: 0.15rem;
    min-height: 3.5rem;
    color: var(--text-3);
    font: 500 0.6875rem 'Lexend';
    text-decoration: none;
    touch-action: manipulation;
  }
  .place:hover {
    color: var(--text);
  }
  .place[aria-current='page'] {
    color: var(--text);
  }
  .glyph {
    position: relative;
    display: grid;
    place-items: center;
    width: 3.25rem;
    height: 1.75rem;
    border-radius: 999px;
    transition: background 150ms var(--ease);
  }
  .place[aria-current='page'] .glyph {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .badge {
    position: absolute;
    top: -2px;
    right: 3px;
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    border-radius: 999px;
    background: var(--accent);
    color: var(--accent-ink);
    font: 600 0.625rem/16px 'Lexend';
    text-align: center;
  }
</style>
