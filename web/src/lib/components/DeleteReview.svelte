<script lang="ts">
  import Button from './Button.svelte';

  /**
   * The one confirmation for deleting an in-progress review. It is inline rather than a modal, and the safe answer
   * is the primary button. Nothing is erased: the review leaves every list, and the row stays in the database.
   */
  interface Props {
    /** What is being deleted, in the sentence: "review" or "draft". */
    noun?: string;
    busy?: boolean;
    onkeep: () => void;
    ondelete: () => void;
  }
  let { noun = 'review', busy = false, onkeep, ondelete }: Props = $props();
</script>

<div class="confirmbox" role="alertdialog" aria-label="Delete this {noun}">
  <p>
    <b>Delete this {noun}?</b> It leaves your list. Nothing is erased.
  </p>
  <div class="btnrow">
    <Button variant="primary" grow onclick={onkeep}>Keep it</Button>
    <Button variant="danger" disabled={busy} onclick={ondelete}>
      {busy ? 'Deleting' : 'Delete'}
    </Button>
  </div>
</div>
