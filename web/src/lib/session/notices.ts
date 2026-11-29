/**
 * The endings a second turn can fix.
 *
 * A notice is how a turn explains why it stopped. Some of those endings are nobody's fault and nothing to redo: a
 * stopped turn, a model that is not set up. The ones here are recoverable: her words are kept, the card is still open,
 * and a fresh turn reads the card as it is now, so the transcript offers Try again beside the sentence (issue #68).
 */
export const RETRYABLE_NOTICES: readonly string[] = [
  'model_unavailable',
  'turn_timeout',
  'turn_budget',
  'step_limit',
];

export function retryableNotice(code: string): boolean {
  return RETRYABLE_NOTICES.includes(code);
}
