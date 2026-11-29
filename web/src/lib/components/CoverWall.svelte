<script lang="ts">
  import { Heart, Star } from '@lucide/svelte';
  import Cover from './Cover.svelte';
  import { wallName } from '../state/wall';

  /**
   * Her works as covers: big enough that the covers are the colour on the screen, with the title in the display face
   * and the rating under it. As a `row` (Home) it scrolls sideways and stops on a cover, so the next one is always
   * partly in view, which is how a thumb knows there is more. As a `grid` (the Library) it wraps, three to a row on a
   * phone. A cover with no image is `Cover`'s stand-in, never a gap.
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
    /** A short fact under the title: when she stopped, or who made a work she means to read. */
    meta?: string;
    /** A line of her own words under the title, such as how far she got. */
    note?: string;
  }
  interface Props {
    items: WallItem[];
    /** The list's name, or the id of the element that names it. One of the two. */
    label?: string;
    labelledby?: string;
    id?: string;
    layout?: 'row' | 'grid';
    onopen: (id: string) => void;
  }
  let { items, label, labelledby, id, layout = 'row', onopen }: Props = $props();

  const stars = (quarters: number) => String(quarters / 4);
  // The picture says nothing to a screen reader, so the button's name is everything a sighted person reads off the tile.
  const nameOf = (item: WallItem) =>
    [wallName(item.title, item.quarters), item.meta, item.badge, item.note]
      .filter(Boolean)
      .join(', ');
</script>

<ul class="wall {layout}" {id} aria-label={label} aria-labelledby={labelledby}>
  {#each items as item (item.id)}
    <li>
      <button type="button" class="tile" onclick={() => onopen(item.id)}>
        <span class="sr">{nameOf(item)}</span>
        <Cover title={item.title} url={item.coverUrl} medium={item.medium} size="xl" />
        <span class="tt" aria-hidden="true">{item.title}</span>
        {#if item.meta}<span class="note" aria-hidden="true">{item.meta}</span>{/if}
        {#if item.badge}<span class="shelf" aria-hidden="true">{item.badge}</span>{/if}
        {#if item.note}<span class="note" aria-hidden="true">{item.note}</span>{/if}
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
  /* The grid wraps instead of scrolling, and sizes its columns to the screen: three on a phone, more on a wide one. */
  .wall.grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(104px, 1fr));
    gap: 1.1rem 0.75rem;
    margin: 0;
    padding: 0.25rem 0 0.5rem;
    overflow: visible;
    scroll-snap-type: none;
  }
  li {
    flex: none;
    width: 118px;
    scroll-snap-align: start;
  }
  .grid li {
    width: auto;
    min-width: 0;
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
  .note {
    font-size: 0.75rem;
    line-height: 1.35;
    color: var(--text-2);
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
