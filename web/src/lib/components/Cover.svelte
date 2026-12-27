<script lang="ts">
  /**
   * A work's cover, or the block that stands in for one until a real image is cached. The stand-in is derived
   * from the medium rather than from a raw colour, so there is still one palette (STANDARDS 5). The image is
   * decorative: the title is always beside it, and an alt repeating it would read the title twice.
   */
  type Variant = 'default' | 'sand' | 'rust' | 'slate' | 'green' | 'plum' | 'teal' | 'ink';
  interface Props {
    title: string;
    url?: string | null;
    variant?: Variant;
    /** The work's medium, which picks the stand-in's colour when no variant is named. */
    medium?: string;
    size?: 'sm' | 'lg' | 'xl';
  }
  let { title, url = null, variant, medium = '', size = 'sm' }: Props = $props();

  // One palette, and the medium is what varies inside it. A named variant always wins, so the gallery's states are
  // unchanged.
  const byMedium: Record<string, Variant> = {
    book: 'sand',
    film: 'slate',
    tv: 'ink',
    game: 'plum',
    album: 'teal',
    theatre: 'rust',
    podcast: 'green',
    website: 'default',
  };
  const tone = $derived(variant ?? byMedium[medium] ?? 'default');

  // A cover that will not load (a missing file, a host that is down) falls back to the stand-in, rather than
  // leaving the browser's broken-image icon in the card. Remembering the URL that failed, not a flag, means a
  // new url gets its own try.
  let failedUrl = $state<string | null>(null);
  const showImage = $derived(Boolean(url) && failedUrl !== url);

  // The stand-in is a tiny printed spine, the way the mockups draw one: the title at the foot of the block. Initials
  // read as a missing image; the title reads as a cover that has not arrived yet.
  const label = $derived(title.trim());
  // Album art is square; a poster or a book cover is tall. The stand-in and a real cover share the shape, so a
  // row does not reflow when the image arrives.
  const square = $derived(medium === 'album');
  // A page's OG image is landscape; the slot matches it so the picture is not cropped to a poster.
  const wide = $derived(medium === 'website');
</script>

<span
  class={[
    'cover',
    tone,
    square && 'square',
    wide && 'wide',
    size === 'lg' && 'lg',
    size === 'xl' && 'xl',
  ]}
  aria-hidden="true"
>
  {#if showImage}
    <img src={url} alt="" loading="lazy" decoding="async" onerror={() => (failedUrl = url)} />
  {:else}
    <span class="tt">{label}</span>
  {/if}
</span>

<style>
  .cover {
    width: 44px;
    aspect-ratio: 2 / 3;
    border-radius: 3px;
    background: color-mix(in oklch, var(--accent) 26%, var(--panel));
    display: grid;
    align-items: end;
    padding: 3px;
    font:
      600 0.375rem/1.1 'Lexend',
      system-ui,
      sans-serif;
    letter-spacing: 0;
    color: color-mix(in oklch, var(--text) 85%, var(--accent));
    overflow: hidden;
    flex: none;
  }
  /* At most three lines, cut at a word boundary, like the title printed up a spine. */
  .cover .tt {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
    /* Sentence case, not the mockup's capitals: a real title is longer than the invented ones, and at this size the
       capitals push a word like "Inheritance" past the cover's width, which broke it mid-word. */
    text-transform: none;
    overflow-wrap: break-word;
    word-break: normal;
  }
  .cover.square {
    aspect-ratio: 1 / 1;
  }
  .cover.wide {
    aspect-ratio: 16 / 10;
  }
  .cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .cover.sand {
    background: color-mix(in oklch, var(--accent) 42%, var(--panel));
  }
  .cover.rust {
    background: color-mix(in oklch, var(--danger) 38%, var(--panel));
  }
  .cover.slate {
    background: color-mix(in oklch, var(--imageread) 34%, var(--panel));
  }
  .cover.green {
    background: color-mix(in oklch, var(--accent) 50%, var(--panel));
  }
  /* A nested mix, because color-mix takes one pair: red and blue make the plum, and the panel darkens it to the
   * rest of the palette. Three colours in one declaration is invalid, and that is how this cover once came out
   * transparent. */
  .cover.plum {
    background: color-mix(
      in oklch,
      color-mix(in oklch, var(--danger) 30%, var(--imageread)) 48%,
      var(--panel)
    );
  }
  .cover.teal {
    background: color-mix(in oklch, var(--imageread) 42%, var(--panel));
  }
  .cover.ink {
    background: color-mix(in oklch, var(--text) 22%, var(--bg));
  }
  .cover.lg {
    width: 84px;
    padding: 6px;
    font-size: 0.5625rem;
    border-radius: 4px;
  }
  /* The cover wall's size: a title on a stand-in is set in the display face, since at this size it is the cover. */
  .cover.xl {
    width: 100%;
    padding: 10px;
    font:
      500 0.9375rem/1.15 'Fraunces',
      Georgia,
      serif;
    border-radius: 6px;
  }
</style>
