<script lang="ts">
  import { Ellipsis } from '@lucide/svelte';
  import type { Component } from 'svelte';

  /**
   * A "more" menu for the actions a screen keeps out from under the thumb: a button that opens a short list, closes on
   * Escape, on a click outside and after a choice, so it can never be left open behind another screen. Each item says
   * what it does in its own words; a destructive one is marked by its colour and its words, never by colour alone.
   */
  export interface MenuItem {
    label: string;
    onselect: () => void;
    icon?: Component;
    danger?: boolean;
  }
  interface Props {
    items: MenuItem[];
    label?: string;
  }
  let { items, label = 'More' }: Props = $props();

  let open = $state(false);
  let root = $state<HTMLDivElement | null>(null);

  // Attached only while open, so a closed menu costs nothing on a page that scrolls all the time. Escape is heard on
  // the document, not on the menu: Safari does not focus a button when it is tapped, so a key handler on the menu
  // never hears the key.
  $effect(() => {
    if (!open) return;
    const away = (event: MouseEvent) => {
      if (root && event.target instanceof Node && !root.contains(event.target)) open = false;
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') open = false;
    };
    document.addEventListener('click', away);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('click', away);
      document.removeEventListener('keydown', escape);
    };
  });

  function choose(item: MenuItem) {
    return () => {
      open = false;
      item.onselect();
    };
  }
</script>

<div class="wrap" bind:this={root}>
  <button
    type="button"
    class="more"
    aria-label={label}
    aria-haspopup="menu"
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <Ellipsis size={20} aria-hidden="true" />
  </button>
  {#if open}
    <div class="menu" role="menu">
      {#each items as item (item.label)}
        {const Icon = $derived(item.icon)}
        <button
          type="button"
          role="menuitem"
          class={{ danger: item.danger }}
          onclick={choose(item)}
        >
          {#if Icon}<Icon size={18} aria-hidden="true" />{/if}
          {item.label}
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .wrap {
    position: relative;
  }
  .more {
    width: 44px;
    height: 44px;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--text-2);
  }
  .more:hover,
  .more[aria-expanded='true'] {
    background: var(--panel);
    color: var(--text);
  }
  .menu {
    position: absolute;
    top: 48px;
    right: 0;
    z-index: 10;
    min-width: 13rem;
    padding: 0.35rem;
    border: 1px solid var(--line);
    border-radius: var(--r-md);
    background: var(--raised);
    box-shadow: 0 12px 28px oklch(0 0 0 / 0.45);
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    width: 100%;
    min-height: 44px;
    padding: 0 0.7rem;
    border: 0;
    border-radius: var(--r-sm);
    background: none;
    color: var(--text);
    font: 400 0.9375rem 'Lexend';
    text-align: left;
  }
  .menu button:hover,
  .menu button:focus-visible {
    background: var(--panel);
  }
  .menu .danger {
    color: var(--danger);
  }
</style>
