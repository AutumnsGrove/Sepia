import { describe, expect, it } from 'vitest';
import { RETRYABLE_NOTICES, retryableNotice } from './notices';

describe('the notices that offer Try again', () => {
  it('offers a second turn after every ending a second turn can fix', () => {
    for (const code of RETRYABLE_NOTICES) {
      expect(retryableNotice(code), code).toBe(true);
    }
    // The step cap is the one that bites in ordinary use: the turn spent its steps and the card has moved on since.
    expect(retryableNotice('step_limit')).toBe(true);
  });

  it('leaves alone the endings that are not hers to redo', () => {
    for (const code of ['stopped', 'model_off', 'drops_opinion', 'preread_unavailable', '']) {
      expect(retryableNotice(code), code).toBe(false);
    }
  });
});
