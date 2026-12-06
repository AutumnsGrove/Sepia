import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { shot } from './shot';

/**
 * The gallery is the unit of visual regression (S10.3): one axe scan per component state on a phone viewport, and a
 * pixel baseline when asked for (`make screenshots`). A pixel diff is evidence, not proof, so look at the diff before
 * updating a baseline; the behavioural assertions live in the Go and Vitest suites.
 */

const states = [
  'buttons',
  'pills',
  'chips',
  'switch',
  'tabs',
  'status',
  'banner',
  'errbox',
  'covers',
  'cloud',
  'list',
  'wall',
  'rating',
  'ix-medium',
  'ix-candidate',
  'ix-describe',
  'ix-form',
  'ix-revisit',
  'ix-same-work',
  'ix-gap',
  'ix-lookup',
  'ix-unknown',
  'screen-split',
  'screen-candidates',
  'screen-describe',
  'screen-draft',
  'screen-repeat-pre-read',
  'screen-saved',
  'screen-unverified',
  'screen-fidelity',
  'screen-editing',
  'screen-missing-rating',
  'screen-stopped',
  'screen-step-limit',
  'screen-chat',
  'screen-chat-confirm',
  'screen-offline',
  'screen-caught-up',
  'screen-working',
  'screen-queued',
  'screen-error',
  'screen-preread-down',
  'screen-lookup-failed',
  'screen-hostile',
  'screen-stale',
  'upd-loading',
  'upd-no-helper',
  'upd-helper-quiet',
  'upd-checking',
  'upd-up-to-date',
  'upd-check-failed',
  'upd-available',
  'upd-blocked',
  'upd-updating',
  'upd-slow',
  'upd-done',
  'upd-failed',
  'upd-rollback-failed',
];

test.describe('the gallery', () => {
  // Not in the `states` list: this one has no section to screenshot, it has a fallback to find. It is the probe for
  // issue #40, where a render error replaced the whole app with SvelteKit's bare 500 page.
  test('a screen that throws keeps the app and offers a way out', async ({ page }) => {
    await page.goto('/gallery?state=boundary');
    await expect(page.getByRole('heading', { name: 'This screen did not load' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Back' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Reload' })).toBeVisible();
    // The fallback is a screen inside the app, not the whole document.
    await expect(page.locator('main')).toHaveCount(1);
  });

  test('a path that does not exist says so, and points home', async ({ page }) => {
    await page.goto('/no-such-screen');
    await expect(page.getByRole('heading', { name: 'There is nothing here' })).toBeVisible();
    // The bar has a Home link too, so this one is found inside the message.
    await expect(page.getByRole('alert').getByRole('link', { name: 'Home' })).toBeVisible();
  });

  test('lists every state', async ({ page }) => {
    await page.goto('/gallery');
    await expect(page.getByRole('heading', { level: 1, name: 'Gallery' })).toBeVisible();
    for (const state of states) {
      await expect(page.getByRole('link', { name: state, exact: true })).toBeVisible();
    }
  });

  // Issue #68: the step cap is the ending a second turn fixes, so it offers the second turn. Issue #66: the reason the
  // Save button is off is a full line above the bar rather than a squeezed middle column.
  test('the step cap offers Try again, and a disabled Save says why', async ({ page }) => {
    await page.goto('/gallery?state=screen-step-limit');
    await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Save entry' })).toBeDisabled();
    await expect(
      page.getByRole('status').filter({ hasText: 'Add a rating to save' }),
    ).toBeVisible();
  });

  // The card's three ways on are values the agent switches on, so the words on the button are not the contract: the
  // value it sends is. "Log without details" sent `log_without`, which the agent does not know, so the tap answered
  // "Sepia could not take that" instead of logging the review (issue #86).
  test('a failed lookup offers three answers, and each is the value the agent knows', async ({
    page,
  }) => {
    await page.goto('/gallery?state=ix-lookup');
    const status = page.getByRole('status');
    for (const [button, value] of [
      ['Try again', 'retry'],
      ['Ask Polaris', 'ask_polaris'],
      ['Log without details', 'log_without_details'],
    ] as const) {
      await page.goto('/gallery?state=ix-lookup');
      await page.getByRole('button', { name: button }).click();
      await expect(status).toContainText(`"value":"${value}"`);
    }
  });

  test('a question this build cannot draw says so and offers a way past it', async ({ page }) => {
    await page.goto('/gallery?state=ix-unknown');
    await expect(page.getByText('This question could not be shown.')).toBeVisible();
    await page.getByRole('button', { name: 'Skip' }).click();
    await expect(page.getByRole('status')).toContainText('"value":null');
  });

  for (const state of states) {
    test(`${state} renders, passes axe and matches its baseline when asked`, async ({ page }) => {
      await page.goto(`/gallery?state=${state}`);
      // The heading for one state is the small uppercase label, so wait for the section itself.
      await expect(page.locator('section').first()).toBeVisible();

      const results = await new AxeBuilder({ page }).analyze();
      expect(results.violations).toEqual([]);

      await shot(page, `gallery-${state}.png`);
    });
  }
});
