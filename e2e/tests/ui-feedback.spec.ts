import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { step, submitBrief, waitForMockApi } from './helpers';

test.beforeAll(async ({ request }) => waitForMockApi(request));

// Holds the answers of one endpoint until release is called.
async function holdAnswers(page: Page, endpoint: 'segment' | 'content') {
  let release = () => {};
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/api/campaigns/*/${endpoint}`, async (route) => {
    await released;
    await route.continue();
  });
  return async () => {
    release();
    await page.unrouteAll({ behavior: 'wait' });
  };
}

async function measure(page: Page) {
  return page.evaluate(() => ({
    scroll: window.scrollY,
    height: document.documentElement.scrollHeight,
  }));
}

test('mock mode: a permanent note, visible progress and new texts', async ({ page }) => {
  const audience = step(page, 'audience');
  const content = step(page, 'content');
  const audienceNumbers = audience.locator('dd.metric__value');
  const preview = content.locator('.previews');

  for (const { width, height } of [
    { width: 1280, height: 720 },
    { width: 375, height: 720 },
  ]) {
    await page.setViewportSize({ width, height });
    await submitBrief(page);
    await expect(page.getByRole('note')).toContainText('Örnek mod');

    // The first generation.
    const generate = content.getByRole('button', { name: 'İçerik üret', exact: true });
    await expect(generate).toBeEnabled();
    await generate.scrollIntoViewIfNeeded();
    let before = await measure(page);
    let release = await holdAnswers(page, 'content');
    await generate.click();
    await expect(content.getByText('Claude SMS ve email metnini yazıyor…')).toBeVisible();
    await expect(generate).toBeDisabled();
    await expect(content).toHaveAttribute('aria-busy', 'true');
    expect(await measure(page)).toEqual(before);
    await release();

    // The same for generating again; the text changes.
    const regenerate = content.getByRole('button', { name: 'İçeriği yeniden üret' });
    await expect(regenerate).toBeEnabled();
    const firstText = await preview.innerText();
    await regenerate.scrollIntoViewIfNeeded();
    before = await measure(page);
    release = await holdAnswers(page, 'content');
    await regenerate.click();
    await expect(content.getByText('Claude SMS ve email metnini yazıyor…')).toBeVisible();
    await expect(regenerate).toBeDisabled();
    expect(await measure(page)).toEqual(before);
    await release();
    await expect(regenerate).toBeEnabled();
    expect(await preview.innerText()).not.toBe(firstText);

    // The audience is the same every time.
    const numbers = await audienceNumbers.allInnerTexts();
    const rule = await audience.locator('.rule').innerText();
    const propose = audience.getByRole('button', { name: 'Kitleyi yeniden öner' });
    await propose.scrollIntoViewIfNeeded();
    before = await measure(page);
    release = await holdAnswers(page, 'segment');
    await propose.click();
    await expect(audience.getByText('Claude kitleyi öneriyor…')).toBeVisible();
    await expect(propose).toBeDisabled();
    expect(await measure(page)).toEqual(before);
    await release();
    await expect(propose).toBeEnabled();
    await expect(audience.getByText('Kitle yeniden önerilirse')).toHaveCount(0);
    expect(await audienceNumbers.allInnerTexts()).toEqual(numbers);
    expect(await audience.locator('.rule').innerText()).toBe(rule);
  }
});
