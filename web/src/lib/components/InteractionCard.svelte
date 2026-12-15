<script lang="ts">
  import { CircleAlert, Globe, RotateCcw, ScanText } from '@lucide/svelte';
  import Button from './Button.svelte';
  import Chip from './Chip.svelte';
  import Cloud from './Cloud.svelte';
  import Cover from './Cover.svelte';
  import Rating from './Rating.svelte';
  import Tabs from './Tabs.svelte';
  import { lookupSentence } from '../session/copy';
  import { revisitMeta } from '../state/reading';
  import { describeAnswer, questionAnswer, skippedQuestions } from '../session/answers';
  import { untrack } from 'svelte';
  import { browserStorage, loadDraft, saveDraft } from '../session/answerDrafts';

  /**
   * Every kind of question the agent can ask is one card, because a person should not have to learn a new
   * interface per question. Nothing is pre-selected, a guessed chip is dashed until she taps it, and the answer
   * leaves as one `interaction_response` the session engine applies.
   *
   * The payload is free-form in the contract (`{}`), so each kind's shape is read here with a local type. The
   * golden examples in api/examples/ are the shapes this is written against.
   */
  type Option = { value: string; label: string; hint?: string };
  type Candidate = {
    id: string;
    title: string;
    year?: number;
    creator?: string;
    medium?: string;
    thumb_url?: string;
  };
  type Tag = { value: string; label: string; tone?: string };
  type Category = {
    id: string;
    label: string;
    covered?: boolean;
    tags: Tag[];
    hints?: string[];
    suggestions?: string[];
  };
  type Question = { id: string; prompt: string; type: string; options?: string[]; hint?: string };

  /** The tab labels the mockups draw. The full category name stays on the panel and every chip keeps its own word. */
  const TAB_LABELS: Record<string, string> = {
    characters: 'Characters',
    plot: 'Plot',
    setting: 'Setting',
    writing: 'Writing',
    songs: 'Songs',
    lyrics: 'Lyrics',
    production: 'Production',
    performance: 'Voice',
    feel: 'Feel',
    content_warnings: 'Warnings',
  };

  interface Props {
    kind: string;
    payload: Record<string, unknown>;
    /** The interaction's id, which keys the in-progress draft so a remount can restore it. */
    id?: string;
    disabled?: boolean;
    onanswer: (value: unknown) => void;
  }
  let { kind, payload, id = '', disabled = false, onanswer }: Props = $props();

  const options = $derived((payload.options as Option[] | undefined) ?? []);
  const candidates = $derived((payload.candidates as Candidate[] | undefined) ?? []);
  const noneLabel = $derived((payload.none_label as string | undefined) ?? 'None of these');
  const categories = $derived((payload.categories as Category[] | undefined) ?? []);
  const questions = $derived((payload.questions as Question[] | undefined) ?? []);
  const previous = $derived((payload.previous as Record<string, unknown> | undefined) ?? {});
  const prompt = $derived((payload.prompt as string | undefined) ?? '');
  const reason = $derived((payload.reason as string | undefined) ?? '');
  const service = $derived((payload.service as string | undefined) ?? 'the service');
  const canAskPolaris = $derived(payload.can_ask_polaris === true);
  const gapField = $derived((payload.field as string | undefined) ?? '');

  // The work already in the library, named the way she would say it: title, year, creator. A near-match is usually a
  // provider id she does not care about, so the card says what it found rather than what disagreed.
  function sameWorkLine(found: Record<string, unknown>): string {
    const title = typeof found.title === 'string' ? found.title : '';
    if (!title) return 'This looks like a work already in your library.';
    const year = typeof found.year === 'number' && found.year > 0 ? ` (${found.year})` : '';
    const creator =
      typeof found.creator === 'string' && found.creator ? ` by ${found.creator}` : '';
    return `You already have ${title}${year}${creator} in your library.`;
  }

  // The tab she picked, or the first category until she picks one. Deriving it keeps the component honest when
  // a new interaction replaces the categories under it.
  // The draft is restored from sessionStorage: a swipe-back remounts this component while the interaction is still
  // open, and losing the taps made the card look like it had forgotten her answers.
  const storage = browserStorage();
  const draft = loadDraft(
    storage,
    untrack(() => id),
  );
  let picked = $state<string | null>(draft.picked ?? null);
  // A confident suggestion is circled and counts as picked until she taps it off. The draft wins when there is one:
  // a remount after she removed a suggestion must not put it back.
  function initialChosen(): Record<string, string[]> {
    // The answered summary passes her picks back as `selected`; a draft from a remount wins over both.
    const prior = (payload.selected as Record<string, string[]> | undefined) ?? {};
    const out: Record<string, string[]> = { ...prior, ...(draft.chosen ?? {}) };
    for (const category of (payload.categories as Category[] | undefined) ?? []) {
      if (out[category.id] !== undefined) continue;
      const suggestions = category.suggestions ?? [];
      if (suggestions.length > 0) out[category.id] = [...suggestions];
    }
    return out;
  }
  // Arrays rather than Sets: they are copied on every change, so Svelte sees the update and there is no
  // mutable reactive instance to reason about.
  let chosen = $state<Record<string, string[]>>(initialChosen());
  let answers = $state<Record<string, string>>(draft.answers ?? {});
  let rating = $state(draft.rating ?? 0);

  $effect(() => {
    saveDraft(storage, id, { picked: picked ?? undefined, chosen, answers, rating });
  });

  const tab = $derived(picked ?? categories[0]?.id ?? '');
  const activeCategory = $derived(
    categories.find((category) => category.id === tab) ?? categories[0],
  );
  // The hintline above the tabs already says "Pick any that fit, or none", so the panel adds a note only when it has
  // something the hintline does not: that she mentioned the category, or that some chips are dashed guesses.
  const activeNote = $derived(activeCategory ? describeNote(activeCategory) : '');
  const activeSet = $derived(chosen[tab] ?? []);
  const describeIndex = $derived(categories.findIndex((category) => category.id === tab));
  const atEnd = $derived(describeIndex < 0 || describeIndex >= categories.length - 1);

  const tabs = $derived(
    categories.map((category) => ({
      id: category.id,
      // A tab is a shelf-width word: the bank's "Setting and world" is the panel's name, not a tab's, and seven of
      // them at full length overflow the row. An unknown category keeps whatever the bank called it.
      label: TAB_LABELS[category.id] ?? category.label,
      count: chosen[category.id]?.length ?? 0,
    })),
  );

  function isHint(category: Category, tag: Tag): boolean {
    return (category.hints ?? []).includes(tag.value);
  }

  /**
   * What the panel says above the chips. The mockup promises "You mentioned this" only where her words were read, and
   * explains the dashed guesses only where there are some: a category she did not mention must not claim she did.
   */
  function describeNote(category: Category): string {
    const mentioned = category.covered === true;
    const guessed = (category.hints ?? []).length > 0;
    const suggested = (category.suggestions ?? []).length > 0;
    if (suggested && guessed) {
      return 'Circled ones are suggestions from your words; tap to remove. Dashed ones are guesses; tap to add.';
    }
    if (suggested) return 'Circled ones are suggestions from your words; tap to remove.';
    if (guessed) return 'Dashed ones are guesses from your words; tap to add.';
    if (mentioned) return 'You mentioned this.';
    return '';
  }

  function toggleTag(categoryID: string, value: string) {
    const current = chosen[categoryID] ?? [];
    const next = current.includes(value)
      ? current.filter((item) => item !== value)
      : [...current, value];
    chosen = { ...chosen, [categoryID]: next };
  }

  function allTags(): string[] {
    return Object.values(chosen).flat();
  }

  function submitDescribe() {
    onanswer(describeAnswer(chosen));
  }

  // One category per step. Next never finishes: only the last step's Next, or the small Done in the corner, does.
  function nextCategory() {
    if (atEnd) {
      submitDescribe();
      return;
    }
    picked = categories[describeIndex + 1].id;
  }

  function previousCategory() {
    if (describeIndex > 0) picked = categories[describeIndex - 1].id;
  }

  function submitQuestions() {
    onanswer(questionAnswer(answers));
  }
</script>

<div class="ix">
  {#if kind === 'choose_medium'}
    <p class="q">Which one was it?</p>
    <p class="hintline">Your words could be more than one thing.</p>
    <div class="opts">
      {#each options as option (option.value)}
        <button
          type="button"
          class="opt"
          {disabled}
          onclick={() => onanswer({ value: option.value })}
        >
          <span class="l">{option.label}</span>
          {#if option.hint}<span class="s">{option.hint}</span>{/if}
        </button>
      {/each}
    </div>
  {:else if kind === 'choose_candidate'}
    <p class="q">Which one?</p>
    <!-- Neutral on purpose: the same card picks the work for a review, a work she stopped, and a work she means to
         read, and "the one you finished" was not true for two of the three. -->
    <p class="hintline">Tap the one you mean.</p>
    <div class="opts">
      {#each candidates as candidate (candidate.id)}
        <button
          type="button"
          class="opt cand"
          {disabled}
          onclick={() => onanswer({ value: candidate.id })}
        >
          <Cover
            title={candidate.title}
            url={candidate.thumb_url ?? null}
            medium={candidate.medium}
            size="sm"
          />
          <span class="body">
            <span class="tt">{candidate.title}</span>
            <span class="mm">
              {[candidate.creator, candidate.year].filter(Boolean).join(' · ')}
            </span>
          </span>
        </button>
      {/each}
      <button type="button" class="opt" {disabled} onclick={() => onanswer({ value: null })}>
        <span class="l">{noneLabel}</span>
      </button>
    </div>
  {:else if kind === 'describe'}
    <div class="ixhead">
      <p class="q">Describe it</p>
      <button type="button" class="donecorner" {disabled} onclick={submitDescribe}>
        <span class="boxcheck" aria-hidden="true"></span> Done
      </button>
    </div>
    <p class="hintline">Pick any that fit, or none.</p>
    <Tabs {tabs} selected={tab} label="Categories" onselect={(id) => (picked = id)} />
    <div class="cloudwrap" role="tabpanel" id="panel-{tab}" aria-labelledby="tab-{tab}">
      {#if activeCategory}
        {#if activeNote}<p class="cloudnote">{activeNote}</p>{/if}
        <Cloud label={activeCategory.label}>
          {#each activeCategory.tags as tag (tag.value)}
            <Chip
              look={isHint(activeCategory, tag) ? 'hint' : 'pick'}
              pressed={activeSet.includes(tag.value)}
              {disabled}
              onclick={() => toggleTag(activeCategory.id, tag.value)}
            >
              {tag.label}
            </Chip>
          {/each}
        </Cloud>
      {/if}
    </div>
    <div class="formfoot">
      {#if allTags().length > 0}
        <Button variant="ghost" {disabled} onclick={() => (chosen = {})}>Clear</Button>
      {/if}
      <Button variant="ghost" {disabled} onclick={previousCategory}>Back</Button>
      <Button variant="primary" grow {disabled} onclick={nextCategory}>Next</Button>
    </div>
  {:else if kind === 'question_form'}
    <div class="ixhead">
      <p class="q">A few questions</p>
      <button type="button" class="donecorner" {disabled} onclick={submitQuestions}>
        <span class="boxcheck" aria-hidden="true"></span> Done
      </button>
    </div>
    <p class="hintline">Every question is optional.</p>
    <div class="qf">
      {#each questions as question (question.id)}
        <div>
          <p class="lab">{question.prompt}</p>
          {#if question.type === 'choice'}
            <div class="pills">
              {#each question.options ?? [] as option (option)}
                <button
                  type="button"
                  class="pill"
                  aria-pressed={answers[question.id] === option}
                  class:hint={question.hint === option && !answers[question.id]}
                  {disabled}
                  onclick={() => (answers = { ...answers, [question.id]: option })}
                >
                  {option}
                </button>
              {/each}
            </div>
            {#if question.hint}
              <p class="hintnote">A guess from your words. Nothing is chosen until you tap.</p>
            {/if}
          {:else}
            <input
              class="field"
              type="text"
              placeholder="In your own words"
              value={answers[question.id] ?? ''}
              aria-label={question.prompt}
              {disabled}
              oninput={(event) =>
                (answers = { ...answers, [question.id]: event.currentTarget.value })}
            />
          {/if}
        </div>
      {/each}
    </div>
    <div class="formfoot">
      <Button variant="ghost" {disabled} onclick={() => onanswer(skippedQuestions())}>Skip</Button>
    </div>
  {:else if kind === 'revisit_choice'}
    <p class="q">You have logged this before.</p>
    <p class="hintline">
      {revisitMeta(previous)}{#if typeof previous.verdict === 'string' && previous.verdict}— “{previous.verdict}”{/if}
    </p>
    <div class="opts">
      {#each options as option (option.value)}
        <button
          type="button"
          class="opt"
          {disabled}
          onclick={() => onanswer({ value: option.value })}
        >
          <span class="l">{option.label}</span>
        </button>
      {/each}
    </div>
  {:else if kind === 'same_work_choice'}
    <p class="q">Is this the same work?</p>
    <p class="hintline">{sameWorkLine(previous)}</p>
    <div class="opts">
      {#each options as option (option.value)}
        <button
          type="button"
          class="opt"
          {disabled}
          onclick={() => onanswer({ value: option.value })}
        >
          <span class="l">{option.label}</span>
        </button>
      {/each}
    </div>
  {:else if kind === 'fill_gap'}
    <p class="q">{prompt || 'One thing is missing.'}</p>
    {#if gapField === 'rating'}
      <p class="hintline">A quarter of a star at a time.</p>
      <Rating quarters={rating} onchange={(value) => (rating = value)} readonly={disabled} />
      <div class="formfoot">
        <Button variant="ghost" {disabled} onclick={() => onanswer({ value: null })}>Skip</Button>
        <Button variant="primary" grow {disabled} onclick={() => onanswer({ value: rating })}>
          {rating === 0 ? 'Leave it empty' : 'Set it'}
        </Button>
      </div>
    {:else}
      <input
        class="field"
        type="text"
        placeholder="In your own words"
        aria-label={prompt || 'The missing detail'}
        {disabled}
        oninput={(event) => (answers = { value: event.currentTarget.value })}
      />
      <div class="formfoot">
        <Button variant="ghost" {disabled} onclick={() => onanswer({ value: null })}>Skip</Button>
        <Button
          variant="primary"
          grow
          {disabled}
          onclick={() => onanswer({ value: answers.value ?? '' })}
        >
          Set it
        </Button>
      </div>
    {/if}
  {:else if kind === 'lookup_failed'}
    <p class="q"><CircleAlert size={18} aria-hidden="true" />{lookupSentence(service)}</p>
    <p class="hintline">{reason || 'It did not answer.'}</p>
    <div class="opts">
      <Button {disabled} onclick={() => onanswer({ value: 'retry' })}>
        <RotateCcw size={16} aria-hidden="true" /> Try again
      </Button>
      {#if canAskPolaris}
        <Button {disabled} onclick={() => onanswer({ value: 'ask_polaris' })}>
          <Globe size={16} aria-hidden="true" /> Ask Polaris
        </Button>
      {/if}
      <Button variant="ghost" {disabled} onclick={() => onanswer({ value: 'log_without_details' })}>
        <ScanText size={16} aria-hidden="true" /> Log without details
      </Button>
    </div>
  {:else}
    <p class="q">This question could not be shown.</p>
    <p class="hintline">Skip it and keep going.</p>
    <div class="formfoot">
      <Button variant="ghost" {disabled} onclick={() => onanswer({ value: null })}>Skip</Button>
    </div>
  {/if}
</div>

<style>
  .ix {
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: var(--r-lg);
    padding: 1rem;
  }
  .q {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font:
      500 1rem 'Lexend',
      system-ui,
      sans-serif;
    margin: 0 0 0.15rem;
  }
  .q :global(svg) {
    color: var(--danger);
    flex: none;
  }
  .ixhead {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .ixhead .q {
    flex: 1;
  }
  /* The quiet way out of a step. It is deliberately not a primary button: Next is what a thumb should find. */
  .donecorner {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    min-height: 32px;
    padding: 0 0.5rem;
    margin: -0.25rem -0.25rem 0 0;
    border: 0;
    border-radius: var(--r-sm);
    background: none;
    color: var(--text-2);
    font-size: 0.8125rem;
  }
  .donecorner:hover,
  .donecorner:focus-visible {
    background: var(--raised);
    color: var(--text);
  }
  .boxcheck {
    width: 14px;
    height: 14px;
    border: 1.5px solid var(--text-3);
    border-radius: 3px;
    display: inline-block;
  }
  .hintline {
    font-size: 0.8125rem;
    color: var(--text-3);
    margin: 0 0 0.85rem;
  }
  .opts {
    display: grid;
    gap: 0.5rem;
  }
  .opt {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    min-height: 52px;
    padding: 0.5rem 0.9rem;
    text-align: left;
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: var(--r-md);
    transition:
      background 150ms var(--ease),
      border-color 150ms var(--ease);
    color: inherit;
  }
  .opt:hover {
    background: var(--raised);
  }
  .opt:disabled {
    opacity: 0.45;
  }
  .opt.cand {
    display: grid;
    grid-template-columns: 44px 1fr;
    gap: 0.8rem;
    align-items: center;
  }
  .l {
    flex: 1;
    font-size: 0.9375rem;
  }
  .s {
    font-size: 0.8125rem;
    color: var(--text-3);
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
  }
  .mm {
    font-size: 0.8125rem;
    color: var(--text-2);
  }
  .cloudwrap {
    margin-top: 0.9rem;
  }
  .cloudnote {
    margin: 0 0 0.8rem;
    font-size: 0.8125rem;
    color: var(--text-3);
    line-height: 1.5;
  }
  .formfoot {
    display: flex;
    gap: 0.6rem;
    margin-top: 1.1rem;
  }
  .formfoot :global(.btn) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
  }
  .qf {
    display: grid;
    gap: 1.1rem;
  }
  .lab {
    font-size: 0.9375rem;
    margin: 0 0 0.5rem;
  }
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: 0.45rem;
  }
  .pill {
    min-height: 44px;
    padding: 0 0.95rem;
    border-radius: 999px;
    background: var(--bg);
    border: 1px solid var(--line);
    font-size: 0.875rem;
    color: var(--text);
    transition:
      background 150ms var(--ease),
      border-color 150ms var(--ease);
  }
  .pill:hover {
    background: var(--raised);
  }
  .pill[aria-pressed='true'] {
    background: var(--accent-soft);
    border-color: var(--accent);
  }
  .pill.hint {
    border: 1.5px dashed var(--text-3);
  }
  .hintnote {
    font-size: 0.75rem;
    color: var(--text-3);
    margin: 0.45rem 0 0;
  }
  .field {
    width: 100%;
    min-height: 48px;
    padding: 0.7rem 0.9rem;
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: var(--r-md);
    outline: none;
    color: var(--text);
  }
  .field:focus {
    border-color: var(--accent);
  }
  .field::placeholder {
    color: var(--text-3);
  }
</style>
