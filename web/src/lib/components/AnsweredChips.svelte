<script lang="ts">
  import { untrack } from 'svelte';
  import Button from './Button.svelte';
  import InteractionCard from './InteractionCard.svelte';
  import type { Answer } from '../contract/events';
  import type { AnsweredInteraction } from '../state/session';

  /**
   * A Describe card she has answered, kept as a collapsed summary so Done is not a point of no return. Edit reopens
   * the same chips with her picks already filled in; the server marks the old answers superseded and publishes the
   * new ones.
   */
  interface Props {
    answered: AnsweredInteraction;
    /** The card's current answers, which win over the interaction's resolution after an edit. */
    answers?: Answer[];
    /** A saved session has nothing to edit. */
    disabled?: boolean;
    onreplace?: (selected: Record<string, string[]>) => void;
  }
  let { answered, answers = [], disabled = false, onreplace }: Props = $props();

  /** The tag answers as a category to values map, which is the shape the Describe card uses. */
  function tagPicks(list: Answer[]): Record<string, string[]> {
    const out: Record<string, string[]> = {};
    for (const answer of list) {
      if (answer.answer_type !== 'tags' || !answer.category) continue;
      const values = answer.values ?? [];
      if (values.length > 0) out[answer.category] = [...values];
    }
    return out;
  }

  let picks = $state<Record<string, string[]>>(
    untrack(() => {
      const fromCard = tagPicks(answers);
      if (Object.keys(fromCard).length > 0) return fromCard;
      return { ...((answered.resolution?.selected ?? {}) as Record<string, string[]>) };
    }),
  );
  let editing = $state(false);


  const values = $derived(
    Object.entries(picks).flatMap(([category, list]) =>
      list.map((value) => ({ category, value, label: labelFor(category, value) })),
    ),
  );

  // The payload has the labels; the resolution has the stable values.
  function labelFor(categoryID: string, value: string): string {
    const categories = (answered.payload.categories ?? []) as {
      id: string;
      tags: { value: string; label: string }[];
    }[];
    const category = categories.find((item) => item.id === categoryID);
    return category?.tags.find((tag) => tag.value === value)?.label ?? value;
  }

  function submitted(answer: unknown) {
    const next = ((answer as { selected?: Record<string, string[]> })?.selected ?? {}) as Record<
      string,
      string[]
    >;
    picks = next;
    editing = false;
    onreplace?.(next);
  }
</script>

{#if editing}
  <div class="editwrap">
    <InteractionCard
      kind="describe"
      id={'edit-' + answered.id}
      payload={{ ...answered.payload, selected: picks }}
      {disabled}
      onanswer={submitted}
    />
  </div>
{:else}
  <section class="answered" aria-label="Your chips">
    <div class="head">
      <span class="lbl">Your picks</span>
      <span class="count">{values.length} chosen</span>
      {#if !disabled && onreplace}
        <Button size="sm" variant="ghost" onclick={() => (editing = true)}>Edit</Button>
      {/if}
    </div>
    {#if values.length > 0}
      <div class="chips">
        {#each values as item (item.category + ':' + item.value)}
          <span class="chip on">{item.label}</span>
        {/each}
      </div>
    {:else}
      <p class="none">No chips picked.</p>
    {/if}
  </section>
{/if}

<style>
  .answered {
    margin: 0.9rem 0 0;
    padding: 0.7rem 0.85rem;
    border: 1px solid var(--line);
    border-radius: var(--r-md);
    background: var(--panel);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  .lbl {
    flex: 1;
    font: 500 0.6875rem 'Lexend';
    letter-spacing: 0.09em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .count {
    font-size: 0.75rem;
    color: var(--text-3);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-top: 0.45rem;
  }
  .chip.on {
    padding: 0.15rem 0.55rem;
    border-radius: 999px;
    background: var(--accent-soft);
    border: 1px solid var(--accent);
    font-size: 0.8125rem;
    color: var(--text);
  }
  .none {
    margin: 0.35rem 0 0;
    font-size: 0.8125rem;
    color: var(--text-2);
  }
  .editwrap {
    margin: 0.9rem 0 0;
  }
</style>
