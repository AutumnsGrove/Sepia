import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

/**
 * The way around the app (issue #70): the same four labelled places on every screen, a review that can always be
 * left, and a bar that never covers what she is typing into. She "got stuck in a review screen for a minute", and
 * these are the cases that were true then: a review with nothing behind it in the history, and a review reached from
 * somewhere that was not Home.
 */

const bar = (page: Page) => page.getByRole('navigation', { name: 'Main' });

async function startReview(page: Page) {
  await page.goto('/new');
  await expect(page).toHaveURL(/\/s\/[^/]+$/);
  await expect(page.getByLabel('Say what you thought')).toBeVisible();
}

test.describe('the bar', () => {
  for (const [name, path] of [
    ['Home', '/'],
    ['the Library', '/library'],
    ['Drafts', '/drafts'],
    ['Settings', '/settings'],
  ] as const) {
    test(`leads to the four places from ${name}`, async ({ page }) => {
      await page.goto(path);
      for (const label of ['Home', 'Library', /^Drafts/, 'Settings']) {
        await expect(bar(page).getByRole('link', { name: label })).toBeVisible();
      }
    });
  }

  test('is there on a review in progress, and Library is one tap away', async ({ page }) => {
    await startReview(page);
    await expect(bar(page).getByRole('link', { name: 'Library' })).toBeVisible();
    await bar(page).getByRole('link', { name: 'Library' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Library' })).toBeVisible();
  });

  test('marks the place she is in, and marks nothing on a review', async ({ page }) => {
    await page.goto('/library');
    await expect(bar(page).getByRole('link', { name: 'Library' })).toHaveAttribute(
      'aria-current',
      'page',
    );
    await expect(bar(page).getByRole('link', { name: 'Home' })).not.toHaveAttribute('aria-current');

    await startReview(page);
    await expect(bar(page).locator('[aria-current="page"]')).toHaveCount(0);
  });

  test('keeps the composer above it, on Home and on a review', async ({ page }) => {
    // Scrolled into view, the composer must end above the bar. A page taller than the screen puts it below the fold,
    // which is not the same as under the bar, so it is scrolled to first.
    const clear = async () => {
      const composer = page.getByLabel('Say what you thought');
      await composer.scrollIntoViewIfNeeded();
      const box = await composer.boundingBox();
      const top = (await bar(page).boundingBox())?.y ?? 0;
      expect(box).not.toBeNull();
      expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(top);
    };

    await page.goto('/');
    await clear();
    await startReview(page);
    await clear();
  });

  test('passes axe on Home and on a review', async ({ page }) => {
    await page.goto('/');
    await expect(bar(page)).toBeVisible();
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);

    await startReview(page);
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  });

  test('stays off the gallery', async ({ page }) => {
    await page.goto('/gallery?state=buttons');
    await expect(page.locator('section').first()).toBeVisible();
    await expect(bar(page)).toHaveCount(0);
  });
});

test.describe('leaving a review', () => {
  // Issue #70, the sad route: a reload, a link opened fresh or a resumed app leaves nothing useful behind the review.
  test('Back goes Home after a reload', async ({ page }) => {
    await startReview(page);
    await page.reload();
    await expect(page.getByLabel('Say what you thought')).toBeVisible();
    await page.getByRole('button', { name: 'Back' }).click();
    await expect(page).toHaveURL(/\/$/);
  });

  // The bad route: with a history behind it, `history.back()` went wherever she had been, which was Settings here.
  test('Back goes Home even when she came from somewhere else', async ({ page }) => {
    await page.goto('/settings');
    await startReview(page);
    await page.getByRole('button', { name: 'Back' }).click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByLabel('Say what you thought')).toBeVisible();
  });
});
