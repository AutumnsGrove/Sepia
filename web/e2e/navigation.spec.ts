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

  /**
   * The fallback screen is drawn inside the shell, so it inherits the bar's reserved room. Its own `min-height` has to
   * subtract that room too, or the page is exactly `--nav-h` too tall and scrolls under a bar it cannot move.
   */
  test('a screen that does not exist fits, so nothing scrolls behind the bar', async ({ page }) => {
    await page.goto('/no-such-screen');
    await expect(page.getByRole('heading', { name: 'There is nothing here' })).toBeVisible();
    const room = await page.evaluate(() => ({
      viewport: window.innerHeight,
      page: document.documentElement.scrollHeight,
    }));
    expect(room.page).toBeLessThanOrEqual(room.viewport);
  });

  test('keeps the composer above it, on Home and on a review', async ({ page }) => {
    // At the very end of the page the composer must sit above the bar. A page taller than the screen puts the composer
    // below the fold, and scrolling it only just into view would leave it flush with the screen's edge, which is under
    // the bar, so the page is scrolled to its end: the room the bar reserves is what is being tested.
    const clear = async () => {
      const composer = page.getByLabel('Say what you thought');
      await expect(composer).toBeVisible();
      // Make the page taller than the screen whatever the library holds, so this is the case that needs the room.
      await page.evaluate(() => {
        const body = document.querySelector('.scroll') as HTMLElement | null;
        if (body) body.style.minHeight = '2400px';
        window.scrollTo(0, document.documentElement.scrollHeight);
      });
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
    await page.getByRole('button', { name: 'Home' }).click();
    await expect(page).toHaveURL(/\/$/);
  });

  // The bad route: with a history behind it, `history.back()` went wherever she had been, which was Settings here.
  test('Back goes Home even when she came from somewhere else', async ({ page }) => {
    await page.goto('/settings');
    await startReview(page);
    await page.getByRole('button', { name: 'Home' }).click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByLabel('Say what you thought')).toBeVisible();
  });
});

test.describe('the review screen top bar', () => {
  // Delete used to be a trash can beside the title. It is one menu now, and it still asks before it deletes.
  test('keeps Delete behind More, and asks before deleting', async ({ page }) => {
    await startReview(page);
    await expect(page.getByRole('button', { name: 'Delete review' })).toHaveCount(0);

    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Delete review' }).click();
    await expect(page.getByText('Delete this review?')).toBeVisible();
    await page.getByRole('button', { name: 'Keep it' }).click();
    await expect(page.getByText('Delete this review?')).toHaveCount(0);
    await expect(page).toHaveURL(/\/s\/[^/]+$/);
  });

  test('closes the menu on Escape and on a tap outside', async ({ page }) => {
    await startReview(page);
    const more = page.getByRole('button', { name: 'More', exact: true });
    await more.click();
    await expect(page.getByRole('menu')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('menu')).toHaveCount(0);

    await more.click();
    await expect(page.getByRole('menu')).toBeVisible();
    await page.getByLabel('Say what you thought').click();
    await expect(page.getByRole('menu')).toHaveCount(0);
  });

  test('has one heading, the title, even though the card repeats it large', async ({ page }) => {
    await startReview(page);
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
  });
});
