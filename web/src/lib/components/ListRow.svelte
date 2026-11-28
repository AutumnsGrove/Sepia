<script lang="ts">
  import { CircleDashed, Heart, Star, Trash2 } from '@lucide/svelte';
  import Cover from './Cover.svelte';
  import type { SnippetSegment } from '../state/search';

  /**
   * One row in the library or the drafts list. `rating` shows the exact number beside a filled star, because a
   * star fill is a glance and the number is the fact. A draft row says what it is waiting for instead.
   */
  interface Props {
    title: string;
    meta?: string;
    coverUrl?: string | null;
    coverVariant?: 'default' | 'sand' | 'rust' | 'slate' | 'green' | 'plum' | 'teal' | 'ink';
    /** The work's medium, which colours the cover's stand-in when no variant is named. */
    medium?: string;
    /** Quarters of a star, 0 to 20. Null or undefined means no rating yet. */
    quarters?: number | null;
    /** A favourite carries a heart beside its rating, which is a second signal and never the only one. */
    favourite?: boolean;
    /** The sentence under a saved row: what she wrote. */
    note?: string;
    /**
     * The same sentence as runs, for a search result: the matched words are marked and everything else is escaped
     * like any other text. It is a fallback-free alternative to note, so one of the two is rendered.
     */
    noteSegments?: SnippetSegment[];
    /** The quiet right-hand text on a draft: "2 h ago". */
    age?: string;
    /** What a draft is waiting for, shown with its own icon. */
    waiting?: string;
    /** The shelf, when it is not an ordinary finished review: "didn't finish" or "wanted". */
    badge?: string;
    onclick?: () => void;
    /** An in-progress row can be deleted without opening it. Saved rows leave this out. */
    ondelete?: () => void;
  }
  let {
    title,
    meta,
    coverUrl = null,
    coverVariant,
    medium = '',
    quarters = null,
    favourite = false,
    note,
    noteSegments,
    age,
    waiting,
    badge,
    onclick,
    ondelete,
  }: Props = $props();

  // The mockup shows 4.5 and 5, not 4.50: the number is read, not measured.
  const stars = $derived(quarters === null || quarters === undefined ? '' : String(quarters / 4));
  // A draft row has no cover. The mockup's draft is a title, what it is waiting for, and her own line, so a stand-in
  // cover would be a picture of something nobody has picked yet. Derived from `waiting` so every caller is right.
  const bare = $derived(waiting !== undefined);
</script>

<li class="row">
  <button type="button" class="ent" class:nocover={bare} {onclick}>
    {#if !bare}<Cover {title} url={coverUrl} variant={coverVariant} {medium} />{/if}
    <span class="body">
      <span class="tt">{title}</span>
      {#if meta}<span class="mm">{meta}</span>{/if}
      {#if badge}<span class="shelf">{badge}</span>{/if}
      {#if noteSegments && noteSegments.length > 0}
        <span class="sn">
          {#each noteSegments as segment, index (index)}{#if segment.marked}<mark class="m">
                {segment.text}
              </mark>{:else}{segment.text}{/if}{/each}
        </span>
      {:else if note}
        <span class="sn">{note}</span>
      {/if}
      {#if waiting}
        <span class="st"><CircleDashed size={14} aria-hidden="true" />{waiting}</span>
      {/if}
    </span>
    <span class="right">
      {#if favourite || (quarters !== null && quarters !== undefined)}
        <span class="rt">
          {#if favourite}
            <span class="hrt" aria-label="A favourite"><Heart size={13} aria-hidden="true" /></span>
          {/if}
          {#if quarters !== null && quarters !== undefined}
            <span class="stars" aria-label="{stars} out of 5 stars">
              <Star size={14} aria-hidden="true" />
              <span aria-hidden="true">{stars}</span>
            </span>
          {/if}
        </span>
      {/if}
      {#if age}<span class="age">{age}</span>{/if}
    </span>
  </button>
  {#if ondelete}
    <button
      type="button"
      class="del"
      aria-label="Delete {title || 'this draft'}"
      onclick={ondelete}
    >
      <Trash2 size={18} aria-hidden="true" />
    </button>
  {/if}
</li>

<style>
  .row {
    border-bottom: 1px solid var(--line);
    list-style: none;
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }
  .row:last-child {
    border-bottom: 0;
  }
  .ent {
    flex: 1;
    display: grid;
    grid-template-columns: 44px 1fr auto;
    gap: 0.85rem;
    align-items: center;
    padding: 0.75rem 0;
    width: 100%;
    text-align: left;
    background: none;
    border: 0;
    min-height: 72px;
    color: inherit;
  }
  .ent.nocover {
    grid-template-columns: 1fr auto;
  }
  /* A draft can be removed without opening it. It is its own button beside the row, because a button inside the row's
     button is not allowed, and it stays quiet: deleting is not the row's main job. */
  .del {
    flex: none;
    width: 44px;
    height: 44px;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--text-3);
  }
  .del:hover,
  .del:focus-visible {
    background: color-mix(in oklch, var(--danger) 14%, var(--panel));
    color: var(--danger);
  }
  .body {
    display: grid;
    gap: 0.1rem;
    min-width: 0;
  }
  .tt {
    font:
      500 1.0625rem/1.25 'Fraunces',
      Georgia,
      serif;
    font-variation-settings: 'opsz' 24;
    color: var(--text);
  }
  .mm {
    font-size: 0.8125rem;
    color: var(--text-2);
  }
  /* The shelf badge. Quiet on purpose: it is a fact about the row, not a warning about it. */
  .shelf {
    justify-self: start;
    margin-top: 0.15rem;
    padding: 0.05rem 0.4rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    font-size: 0.6875rem;
    letter-spacing: 0.02em;
    color: var(--text-2);
    white-space: nowrap;
  }
  .sn {
    margin-top: 0.25rem;
    font-size: 0.875rem;
    color: var(--text-2);
    line-height: 1.45;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  /* The matched word. A soft wash plus an underline, so the highlight survives the greyscale of a screenshot and
     is not the only signal: the word is different from the ones around it either way. */
  .sn :global(mark.m) {
    background: var(--accent-soft);
    color: var(--text);
    border-radius: 3px;
    padding: 0 2px;
    box-shadow: inset 0 -1.5px 0 var(--accent);
  }
  .st {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.8125rem;
    color: var(--text-2);
    margin-top: 0.2rem;
  }
  /* The dashed circle is the mockup's marker for "not done yet", and the words beside it say what is missing, so
     the shape and the label carry the state together and never the hue alone. */
  .st :global(svg) {
    flex: none;
    color: var(--unverified);
  }
  .right {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 0.2rem;
  }
  .rt {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font:
      500 0.9375rem 'Lexend',
      system-ui,
      sans-serif;
    font-variant-numeric: tabular-nums;
    color: var(--accent);
  }
  .stars {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .rt :global(svg) {
    fill: var(--accent);
    stroke: var(--accent);
  }
  .hrt {
    display: inline-flex;
    margin-right: 0.1rem;
    color: var(--accent);
  }
  .hrt :global(svg) {
    fill: var(--accent);
    stroke: var(--accent);
  }
  .age {
    font-size: 0.75rem;
    color: var(--text-3);
    white-space: nowrap;
  }
</style>
