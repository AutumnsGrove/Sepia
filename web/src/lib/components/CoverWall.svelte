<script lang="ts">
  import { Heart, Star } from '@lucide/svelte';
  import Cover from './Cover.svelte';
  import { wallName } from '../state/wall';

  /**
   * What she read lately, as covers: big enough that the covers are the colour on the screen, with the title in the
   * display face and the rating under it. It scrolls sideways and stops on a cover, so the next one is always partly
   * in view, which is how a thumb knows there is more. A cover with no image is `Cover`'s stand-in, never a gap.
   */
  export interface WallItem {
    id: string;
    title: string;
    medium?: string;
    coverUrl?: string | null;
    quarters?: number | null;
    favourite?: boolean;
    /** The shelf, when it is not an ordinary finished review: "didn't finish" or "wanted". */
    badge?: string;
  }
  interface Props {
    items: WallItem[];
    label: string;
    onopen: (id: string) => void;
  }
  let { items, label, onopen }: Props = $props();

  const stars = (quarters: number) => String(quarters / 4);
</script>

<ul class="wall" aria-label={label}>
  {#each items as item (item.id)}
    <li>
      <button type="button" class="tile" onclick={() => onopen(item.id)}>
        <span class="sr">
          {wallName(item.title, item.quarters)}{item.badge ? `, ${item.badge}` : ''}
        </span>
        <Cover title={item.title} url={item.coverUrl} medium={item.medium} size="xl" />
        <span class="tt" aria-hidden="true">{item.title}</span>
        {#if item.badge}<span class="shelf" aria-hidden="true">{item.badge}</span>{/if}
        {#if item.quarters || item.favourite}
          <span class="rt" aria-hidden="true">
            {#if item.favourite}<Heart size={13} />{/if}
            {#if item.quarters}<Star size={13} />{stars(item.quarters)}{/if}
          </span>
        {/if}
      </button>
    </li>
  {/each}
</ul>

<style>
  .wall {
    display: flex;
    gap: 0.75rem;
    margin: 0 -1rem;
    padding: 0.25rem 1rem 0.5rem;
    list-style: none;
    overflow-x: auto;
    scroll-snap-type: x proximity;
    scroll-padding: 0 1rem;
    scrollbar-width: none;
  }
  .wall::-webkit-scrollbar {
    display: none;
  }
  li {
    flex: none;
    width: 118px;
    scroll-snap-align: start;
  }
  .tile {
    position: relative;
    display: grid;
    gap: 0.4rem;
    width: 100%;
    padding: 0;
    border: 0;
    background: none;
    text-align: left;
    color: inherit;
  }
  .tile:hover .tt {
    text-decoration: underline;
    text-decoration-color: var(--line);
    text-underline-offset: 3px;
  }
  .tt {
    font:
      500 0.9375rem/1.25 'Fraunces',
      Georgia,
      serif;
    font-variation-settings: 'opsz' 24;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .shelf {
    justify-self: start;
    padding: 0.05rem 0.4rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    font-size: 0.6875rem;
    color: var(--text-2);
    white-space: nowrap;
  }
  .rt {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    color: var(--accent);
    font: 500 0.8125rem 'Lexend';
    font-variant-numeric: tabular-nums;
  }
  .rt :global(svg) {
    fill: var(--accent);
    stroke: var(--accent);
  }
</style>
