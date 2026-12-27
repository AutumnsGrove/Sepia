<script lang="ts">
  import { Check, CircleAlert, Clock, House, Info, ArrowUp, Square, Trash2 } from '@lucide/svelte';
  import type { Entry } from '../api/client';
  import { copyFor } from '../contract/codes';
  import { composerState } from '../session/composer';
  import { errorText, problemText, uiCopy } from '../session/copy';
  import { retryableNotice } from '../session/notices';
  import { saveState, waitingOnAnswer } from '../session/requirements';
  import {
    cardMode,
    sessionTitle,
    type PendingMessage,
    type ScreenHandlers,
  } from '../session/screen';
  import type { ConnectionState } from '../socket/machine';
  import type { SessionState } from '../state/session';
  import { isWorking, timeline } from '../state/timeline';
  import AnsweredChips from './AnsweredChips.svelte';
  import Button from './Button.svelte';
  import DeleteReview from './DeleteReview.svelte';
  import EntryCard from './EntryCard.svelte';
  import Errbox from './Errbox.svelte';
  import InteractionCard from './InteractionCard.svelte';
  import OverflowMenu from './OverflowMenu.svelte';
  import Statusbar from './Statusbar.svelte';

  /**
   * The logging screen, state in and callbacks out. It owns no socket and no store: the route hands it the reducer's
   * state and the machine's connection, and the gallery hands it fixtures. That is what keeps a baseline and the
   * real screen from drifting apart.
   */
  interface Props {
    session: SessionState;
    connection: ConnectionState;
    handlers: ScreenHandlers;
    pending?: PendingMessage[];
    savedEntry?: Entry | null;
    versions?: number;
    /** Shown once after a reconnect, then cleared by the route. */
    caughtUp?: boolean;
    /** A refusal from the service, in its own words: a stale edit, a refused action, a lost message. */
    problem?: string;
    /** A message the service refused, put back in the composer so a rejection never loses what she typed. */
    restore?: { seq: number; text: string };
  }
  let {
    session,
    connection,
    handlers,
    pending = [],
    savedEntry = null,
    versions = 0,
    caughtUp = false,
    problem = '',
    restore = { seq: 0, text: '' },
  }: Props = $props();

  let text = $state('');
  let whyOpen = $state(false);
  let confirmingDelete = $state(false);
  let restored = $state(0);
  $effect(() => {
    if (restore.seq !== restored) {
      restored = restore.seq;
      text = restore.text;
    }
  });
  let composer = $state<HTMLTextAreaElement | null>(null);
  let scrollBox = $state<HTMLDivElement | null>(null);
  let lastShownInteraction = $state('');

  // A new card can arrive below the fold, especially after the tall Describe card goes. Bring it into view, so a
  // question card is seen rather than waiting under the transcript.
  $effect(() => {
    const last = session.interactions.at(-1);
    if (!last || last.id === lastShownInteraction) return;
    lastShownInteraction = last.id;
    requestAnimationFrame(() => {
      const card = scrollBox?.querySelector(`[data-interaction="${last.id}"]`);
      card?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    });
  });

  const mode = $derived(cardMode(session, savedEntry));
  const closed = $derived(session.status !== 'active');
  const working = $derived(isWorking(session));
  const rows = $derived(timeline(session));
  // A card can be ready while a question that carries her answer is still open; saving then would drop the answer
  // (issue #46), so the bar says so and Save waits for her answer or her skip. The answer on its way is a moment, not
  // a fault: it says so rather than telling her to do something she has already done (issue #65).
  const answerPending = $derived(
    session.answersPending
      ? uiCopy.answerOnItsWay
      : waitingOnAnswer(session.interactions.map((row) => row.kind))
        ? uiCopy.answerFirst
        : '',
  );
  const save = $derived(saveState(session.draft, answerPending));
  const unverifiedCount = $derived(
    (session.draft?.unverified ?? []).filter((field) => field.from_image !== true).length,
  );
  const need = $derived(
    save.reason ||
      (mode !== 'saved' && unverifiedCount > 0 ? 'Web fields stay unverified until accepted' : ''),
  );
  const composerView = $derived(composerState({ text, working, queue: session.queue, closed }));
  const offline = $derived(
    session.status === 'active' && (connection === 'reconnecting' || connection === 'closed'),
  );
  // A queued message and a closed session are states with their own words; only a refusal needs a line above the
  // composer, and the too-long message is the one she can still fix by editing.
  const composerProblem = $derived(
    composerView.problem === 'too_long' ? problemText('too_long') : '',
  );

  function submit() {
    if (!composerView.sendable) return;
    handlers.onsend(text);
    text = '';
    if (composer) composer.style.height = 'auto';
  }

  function keydown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  }

  function grow(event: Event) {
    const element = event.currentTarget as HTMLTextAreaElement;
    element.style.height = 'auto';
    element.style.height = `${Math.min(element.scrollHeight, 120)}px`;
  }
</script>

<!-- A div, not a main: the screen is a component the gallery renders many of on one page, so the landmark belongs
     to the route that renders one of them. -->
<div class="screen">
  {#if problem}
    <p class="sendproblem" role="alert">{problem}</p>
  {/if}
  <header class="topbar">
    <!-- A fixed way home, always the same: the browser's history is not where a review leads back to. -->
    <button type="button" class="homechip" onclick={handlers.onback}>
      <House size={18} aria-hidden="true" />
      Home
    </button>
    <!-- The screen's one h1. Once the card shows the work's title large, this is read but not drawn a second time. -->
    <h1 class={['t', Boolean(session.draft) && 'sr']}>{sessionTitle(session)}</h1>
    {#if session.status === 'active'}
      <OverflowMenu
        items={[
          {
            label: mode === 'editing' ? 'Delete revision' : 'Delete review',
            icon: Trash2,
            danger: true,
            onselect: () => (confirmingDelete = true),
          },
        ]}
      />
    {/if}
  </header>

  {#if offline}
    <Statusbar state="offline" text={uiCopy.offline} />
  {:else if caughtUp}
    <Statusbar state="ok" text={uiCopy.backOnline} />
  {/if}

  <div class="scroll" bind:this={scrollBox}>
    {#if confirmingDelete}
      <DeleteReview
        noun={mode === 'editing' ? 'revision' : 'review'}
        onkeep={() => (confirmingDelete = false)}
        ondelete={() => {
          confirmingDelete = false;
          handlers.ondiscard();
        }}
      />
    {/if}
    {#if session.status === 'saved'}
      <p class="saved-note"><Check size={16} aria-hidden="true" />{uiCopy.savedNote}</p>
    {/if}
    {#if mode === 'editing'}
      <div class="banner">
        <Info size={16} aria-hidden="true" />
        <span>{uiCopy.editingSaved}</span>
      </div>
    {/if}

    {#each rows as row (row.order)}
      {#if row.kind === 'block'}
        {#if row.block.kind === 'user'}
          <div class="you">
            <div class="who">You</div>
            <p>{row.block.text}</p>
          </div>
        {:else}
          <p class={['agent', row.block.streaming && 'streaming']}>
            {row.block.text}{#if row.block.streaming}<span class="cursor" aria-hidden="true">
                ▍
              </span>{/if}
          </p>
        {/if}
      {:else if row.kind === 'activity'}
        <div class={['act', row.row.live && 'live']}>
          {#if row.row.live}
            <span class="dot" aria-hidden="true"></span>
          {:else if row.row.ok === false}
            <CircleAlert size={14} aria-hidden="true" />
          {:else}
            <Check size={14} aria-hidden="true" />
          {/if}
          <span class="label">{row.row.label}</span>
          {#if session.draft && row.row.tool}
            <button type="button" class="why" onclick={() => (whyOpen = true)}>why</button>
          {/if}
        </div>
      {:else if row.kind === 'notice'}
        <div class={['notice', row.row.level === 'warn' && 'warn']}>
          <Info size={16} aria-hidden="true" />
          <span>{row.row.text || copyFor(row.row.code)}</span>
          {#if retryableNotice(row.row.code)}
            <button type="button" class="linkbtn" onclick={handlers.onretry}>Try again</button>
          {/if}
        </div>
      {:else if row.kind === 'interaction'}
        <div data-interaction={row.interaction.id}>
          <InteractionCard
            kind={row.interaction.kind}
            id={row.interaction.id}
            payload={row.interaction.payload}
            onanswer={(value) => handlers.onanswer(row.interaction.id, value)}
          />
        </div>
      {:else if row.kind === 'answered' && row.answered.kind === 'describe'}
        <AnsweredChips
          answered={row.answered}
          answers={session.draft?.answers ?? []}
          disabled={session.status !== 'active'}
          onreplace={handlers.onreplaceanswers}
        />
      {/if}
    {/each}

    {#each pending as message (message.id)}
      <div class="you pending">
        <div class="who">You</div>
        <p>{message.text}</p>
        <span class="pend">
          <Clock size={13} aria-hidden="true" />
          {message.queued ? uiCopy.queued : uiCopy.offlinePending}
          {#if message.queued}
            <button type="button" class="linkbtn" onclick={() => handlers.oncancel(message.id)}>
              Cancel
            </button>
          {/if}
        </span>
      </div>
    {/each}
    {#if pending.some((message) => message.queued)}
      <p class="hintbelow">{uiCopy.queuedHint}</p>
    {/if}

    {#if session.error}
      <div class="errorwrap">
        <Errbox
          message={errorText(session.error.code, session.error.message)}
          retryable={session.error.retryable}
          onretry={handlers.onretry}
        />
      </div>
    {/if}

    {#if session.draft}
      <EntryCard
        draft={session.draft}
        {mode}
        {savedEntry}
        {versions}
        preread={session.preread}
        {whyOpen}
        onwhyclose={() => (whyOpen = false)}
        onedit={handlers.onedit}
        oninclude={handlers.oninclude}
        onaccept={handlers.onaccept}
        onacceptall={handlers.onacceptall}
        onversions={handlers.onversions}
      />
    {/if}
  </div>

  {#if session.status === 'active'}
    <!-- The bottom block is pinned above the bar as one piece: the reason Save is off explains the button beside it, so
         it cannot scroll away from the buttons, and the composer is where her thumb is before she scrolls anything. A
         card taller than the room left for it used to put all three at the end of the content, under the bar. -->
    <div class="foot">
      {#if session.draft}
        <!-- The reason Save is off is the one sentence that explains the disabled button, so it sits above the bar at
             body size rather than squeezed into the narrow middle column, where it wrapped to two short lines at 390px
             (#66). -->
        <div class="footer">
          {#if need}
            <p class="need" role="status">{need}</p>
          {/if}
          <div class="confirm">
            <Button
              variant="ghost"
              onclick={() => {
                if (mode === 'editing') handlers.ondiscard();
                else confirmingDelete = true;
              }}
            >
              {mode === 'editing' ? uiCopy.cancel : uiCopy.discard}
            </Button>
            <Button variant="primary" disabled={!save.allowed} onclick={handlers.onconfirm}>
              {mode === 'editing' ? uiCopy.saveChanges : uiCopy.save}
            </Button>
          </div>
        </div>
      {/if}

      <form
        class="composer"
        onsubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        {#if composerProblem}
          <p class="composerproblem" role="status">{composerProblem}</p>
        {/if}
        <div class="box">
          <textarea
            bind:this={composer}
            bind:value={text}
            rows="1"
            placeholder={composerView.placeholder}
            aria-label="Say what you thought"
            disabled={composerView.disabled}
            oninput={grow}
            onkeydown={keydown}></textarea>
          {#if working}
            <button type="button" class="send stop" aria-label="Stop" onclick={handlers.onstop}>
              <Square size={16} aria-hidden="true" />
            </button>
          {:else}
            <button
              type="submit"
              class="send"
              aria-label="Send"
              disabled={!composerView.sendable || composerView.disabled}
            >
              <ArrowUp size={20} aria-hidden="true" />
            </button>
          {/if}
        </div>
      </form>
    </div>
  {:else if session.status === 'saved'}
    <div class="confirm">
      {#if handlers.oneditSaved}
        <Button grow onclick={handlers.oneditSaved}>{uiCopy.edit}</Button>
      {/if}
      {#if handlers.onlogAnother}
        <Button grow variant="primary" onclick={handlers.onlogAnother}>{uiCopy.logAnother}</Button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .sendproblem {
    margin: 0;
    padding: 0.5rem 1rem;
    background: color-mix(in oklch, var(--danger) 14%, var(--panel));
    color: var(--text);
    font-size: 0.8125rem;
  }
  .screen {
    display: flex;
    flex-direction: column;
    min-height: calc(100dvh - var(--nav-h, 0px));
    max-width: 44rem;
    margin: 0 auto;
    background: var(--bg);
  }
  .topbar {
    height: 60px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0 0.5rem 0 0.75rem;
  }
  .topbar .t {
    flex: 1;
    margin: 0;
    font:
      500 1.125rem 'Fraunces',
      Georgia,
      serif;
    text-align: center;
    color: var(--text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .homechip {
    margin-right: auto;
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    min-height: 44px;
    padding: 0 0.9rem 0 0.7rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--panel);
    color: var(--text);
    font: 500 0.875rem 'Lexend';
  }
  .homechip:hover {
    background: var(--raised);
  }
  .scroll {
    flex: 1;
    overflow-y: auto;
    padding: 0.25rem 1rem 1.25rem;
    scrollbar-width: none;
  }
  .scroll::-webkit-scrollbar {
    display: none;
  }
  .you {
    margin: 0.9rem 0 0;
  }
  .you .who {
    font: 500 0.6875rem 'Lexend';
    letter-spacing: 0.09em;
    text-transform: uppercase;
    color: var(--text-3);
    margin-bottom: 0.3rem;
  }
  .you p {
    margin: 0;
    font-size: 1.0625rem;
    line-height: 1.65;
    overflow-wrap: anywhere;
  }
  .you.pending {
    margin-top: 1.4rem;
  }
  .you.pending p {
    color: var(--text-2);
  }
  .pend {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    margin-top: 0.4rem;
    font-size: 0.75rem;
    color: var(--text-3);
  }
  .act {
    margin: 0.9rem 0 0;
    font-size: 0.8125rem;
    line-height: 1.4;
    color: var(--text-3);
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .act.live {
    color: var(--text-2);
  }
  /* The label takes the room and wraps inside itself, so a long step keeps its "why" on the same line instead of
     leaving the link alone on a second one. */
  .act .label {
    /* A small basis keeps the label on the same flex line as its "why": with `auto`, the long label's max-content
       width forced the wrap and the link dropped to a line of its own. */
    flex: 1 1 6rem;
    min-width: 0;
  }
  /* The old link was 26x18px with no hover: on a phone it was a miss more often than a tap, and there was no sign
   * that it did anything. It is a 44px row now, with a hover and focus state of its own. */
  .act .why {
    display: inline-flex;
    align-items: center;
    flex: none;
    min-height: 44px;
    margin: -0.55rem -0.55rem -0.55rem 0.1rem;
    padding: 0 0.55rem;
    background: none;
    border: 0;
    border-radius: var(--r-sm);
    line-height: inherit;
    color: var(--text-2);
    text-decoration: underline;
    text-underline-offset: 3px;
    text-decoration-color: var(--line);
    cursor: pointer;
    font-size: 0.8125rem;
  }
  .act .why:hover,
  .act .why:focus-visible {
    background: var(--raised);
    color: var(--text);
    text-decoration-color: var(--text-3);
  }
  .dot {
    width: 8px;
    height: 8px;
    border-radius: 99px;
    background: var(--accent);
    align-self: center;
    animation: pulse 1.4s ease-in-out infinite;
  }
  @keyframes pulse {
    0%,
    100% {
      opacity: 0.35;
    }
    50% {
      opacity: 1;
    }
  }
  .agent {
    margin: 0.9rem 0 0;
    font-size: 0.9375rem;
    color: var(--text-2);
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .cursor {
    color: var(--accent);
  }
  .notice {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    margin: 0.9rem 0 0;
    font-size: 0.8125rem;
    line-height: 1.5;
    color: var(--text-2);
  }
  /* The sentence takes the room it has, and the way on stays on one line at its end: a wrapped "Try / again" reads as
     a broken control rather than as the way out of the turn (issue #68). */
  .notice > span {
    flex: 1;
    min-width: 0;
  }
  .notice .linkbtn {
    flex: none;
    margin-top: -4px;
    white-space: nowrap;
  }
  .notice :global(svg) {
    flex: none;
    margin-top: 2px;
    color: var(--text-3);
  }
  .notice.warn :global(svg) {
    color: var(--unverified);
  }
  .saved-note {
    margin: 1rem 0 0;
    font-size: 0.875rem;
    color: var(--text-2);
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .saved-note :global(svg) {
    color: var(--accent);
  }
  .banner {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: var(--r-md);
    padding: 0.7rem 0.85rem;
    font-size: 0.8125rem;
    color: var(--text-2);
    margin-top: 1rem;
  }
  .banner :global(svg) {
    flex: none;
    margin-top: 2px;
    color: var(--text-3);
  }
  .hintbelow {
    margin: 0;
    padding: 0.35rem 0 0;
    font-size: 0.75rem;
    color: var(--text-3);
  }
  .errorwrap {
    margin-top: 1rem;
  }
  /* The bar that ends an active screen: one border, then the reason Save is off, then the actions. */
  .footer {
    flex: none;
    background: var(--bg);
    border-top: 1px solid var(--line);
  }
  /* Pinned as one block, the way the chat screens pin their composer: the bar is fixed, so anything left in the flow at
     the end of a tall card opens underneath it. The block is opaque, since the card scrolls behind it. */
  .foot {
    flex: none;
    position: sticky;
    bottom: var(--nav-h, 0px);
    background: var(--bg);
  }
  /* Without a reason the bar looks exactly as it did before: one border, then the actions. */
  .footer .confirm {
    border-top: 0;
  }
  .confirm {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.6rem;
    padding: 0.7rem 0.75rem 0.9rem;
    background: var(--bg);
    border-top: 1px solid var(--line);
  }
  /* Why Save is off, in the reading order: above the buttons, full width, at body size in the reading colour. */
  .need {
    margin: 0;
    padding: 0.6rem 0.75rem 0;
    font-size: 0.875rem;
    line-height: 1.45;
    color: var(--text-2);
  }
  .composer {
    flex: none;
    padding: 0.5rem 0.75rem 0.9rem;
    background: var(--bg);
  }
  .composerproblem {
    margin: 0 0 0.4rem;
    font-size: 0.75rem;
    color: var(--danger);
  }
  .box {
    display: flex;
    align-items: flex-end;
    gap: 0.5rem;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 22px;
    padding: 0.35rem 0.35rem 0.35rem 1rem;
    transition: border-color 150ms var(--ease);
  }
  .box:focus-within {
    border-color: var(--accent);
  }
  textarea {
    flex: 1;
    border: 0;
    background: none;
    resize: none;
    outline: none;
    min-height: 44px;
    max-height: 120px;
    padding: 0.65rem 0;
    line-height: 1.4;
    font-size: 1rem;
  }
  textarea::placeholder {
    color: var(--text-3);
  }
  .send {
    width: 44px;
    height: 44px;
    border-radius: 999px;
    border: 0;
    background: var(--accent);
    color: var(--accent-ink);
    display: grid;
    place-items: center;
    flex: none;
    transition: background 150ms var(--ease);
  }
  .send[disabled] {
    background: var(--raised);
    color: var(--text-3);
    cursor: default;
  }
  .send.stop {
    background: var(--raised);
    color: var(--text);
    border: 1px solid var(--line);
  }
  .linkbtn {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    min-height: 32px;
    background: none;
    border: 0;
    padding: 0;
    font-size: 0.75rem;
    color: var(--text-2);
    text-decoration: underline;
    text-underline-offset: 3px;
    text-decoration-color: var(--line);
  }
  @media (prefers-reduced-motion: reduce) {
    .dot {
      animation: none;
    }
  }
</style>
