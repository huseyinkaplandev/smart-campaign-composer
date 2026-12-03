import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { BRIEF, readCampaignId, reachContent, step, submitBrief, waitForMockApi } from './helpers';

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

test('mock mode: a sample data chip, visible progress and new texts', async ({ page }) => {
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
    if (width < 1024) {
      await page.getByRole('button', { name: 'Adımları göster' }).click();
    }
    const chip = page.getByRole('button', { name: 'Örnek veri' });
    const explanation = page.getByRole('tooltip');
    await chip.hover();
    await expect(explanation).toContainText('Bu modda brief okunmaz');
    await page.mouse.move(0, height - 1);
    await expect(explanation).toBeHidden();
    await chip.focus();
    await expect(chip).toHaveAccessibleDescription(
      'Bu modda brief okunmaz, hep aynı örnek kural gelir, içerik birkaç hazır metin arasında döner. Gerçek üretim için anahtar gerekir.'
    );
    await chip.press('Escape');
    await expect(explanation).toBeHidden();
    if (width < 1024) {
      await page.getByRole('button', { name: 'Menüyü kapat' }).click();
    }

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

test('a refresh brings back the same campaign and its delivery', async ({ page }) => {
  test.setTimeout(240_000);
  const campaignId = await readCampaignId(page, () => reachContent(page));
  const summary = page.getByRole('complementary');
  const preview = step(page, 'content').locator('.previews');
  const text = await preview.innerText();
  expect(new URL(page.url()).searchParams.get('campaign')).toBe(`${campaignId}`);

  await page.reload();
  await expect(summary).toContainText(`Kampanya no${campaignId}`);
  await expect(preview).toBeVisible();
  expect(await preview.innerText()).toBe(text);

  await step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' }).click();
  const delivery = step(page, 'delivery');
  await expect(delivery.getByText('Gönderiliyor.')).toBeVisible();
  await page.reload();
  await expect(summary).toContainText(`Kampanya no${campaignId}`);
  await expect(delivery.getByRole('status')).toBeVisible();
  await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible({ timeout: 180_000 });
  const counts = await delivery.getByRole('cell').allInnerTexts();

  await page.reload();
  await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible();
  expect(await delivery.getByRole('cell').allInnerTexts()).toEqual(counts);
});

test('the list of past campaigns opens the one that was left', async ({ page }) => {
  test.setTimeout(240_000);
  const campaignId = await readCampaignId(page, () => reachContent(page));
  const summary = page.getByRole('complementary');
  const delivery = step(page, 'delivery');
  await step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' }).click();
  await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible({ timeout: 180_000 });
  const counts = await delivery.getByRole('cell').allInnerTexts();

  await expect(delivery.getByRole('button', { name: 'Yeni kampanya' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Yeni kampanya' }).click();
  await expect(step(page, 'brief').locator('textarea')).toBeVisible();
  expect(new URL(page.url()).searchParams.get('campaign')).toBeNull();

  const history = page.getByRole('navigation').getByRole('region', { name: 'Geçmiş kampanyalar' });
  expect(await history.getByRole('button').count()).toBeLessThanOrEqual(5);
  const row = history.locator(`[data-campaign="${campaignId}"]`);
  await expect(row).toContainText(BRIEF.slice(0, 40));
  await expect(row).toContainText('Tamamlandı');

  await row.click();
  await expect(summary).toContainText(`Kampanya no${campaignId}`);
  await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible();
  expect(await delivery.getByRole('cell').allInnerTexts()).toEqual(counts);
  await expect(row).toHaveAttribute('aria-current', 'true');
  expect(new URL(page.url()).searchParams.get('campaign')).toBe(`${campaignId}`);
  const campaignAddress = page.url();

  // The list of all campaigns is a view of its own, at any width.
  for (const { width, height } of [
    { width: 375, height: 720 },
    { width: 1280, height: 720 },
  ]) {
    await page.setViewportSize({ width, height });
    if (width < 1024) {
      await page.getByRole('button', { name: 'Adımları göster' }).click();
    }
    await page.getByRole('link', { name: 'Tümünü gör' }).click();
    const list = page.getByRole('main').getByRole('region', { name: 'Geçmiş kampanyalar' });
    const listRow = list.locator(`[data-campaign="${campaignId}"]`);
    await expect(listRow).toContainText('Tamamlandı');
    await expect(listRow).toContainText(/SMS [\d.]+ \/ [\d.]+, Email [\d.]+ \/ [\d.]+ gönderildi/);
    await expect(page.locator('[data-step]')).toHaveCount(0);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    ).toBeLessThanOrEqual(0);

    await page.reload();
    await expect(listRow).toBeVisible();
    await page.goBack();
    expect(page.url()).toBe(campaignAddress);
    await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible();
    await page.goForward();
    await listRow.click();
    await expect(summary).toContainText(`Kampanya no${campaignId}`);
    expect(page.url()).toBe(campaignAddress);
  }
});

test('the new campaign button leaves a draft and a delivery behind', async ({ page }) => {
  test.setTimeout(240_000);
  const history = page.getByRole('navigation').getByRole('region', { name: 'Geçmiş kampanyalar' });
  const newCampaign = page.getByRole('button', { name: 'Yeni kampanya' });
  const textarea = step(page, 'brief').locator('textarea');
  const expectEmptyBrief = async () => {
    await expect(textarea).toHaveValue('');
    await expect(textarea).toBeFocused();
    expect(new URL(page.url()).search).toBe('');
  };

  const draftId = await readCampaignId(page, () => submitBrief(page));
  await expect(
    step(page, 'content').getByRole('button', { name: 'İçerik üret', exact: true })
  ).toBeEnabled();
  await newCampaign.click();
  await expectEmptyBrief();
  await expect(history.locator(`[data-campaign="${draftId}"]`)).toContainText('Kitle hazır');

  const sendingId = await readCampaignId(page, () => reachContent(page));
  await step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' }).click();
  await expect(step(page, 'delivery').getByText('Gönderiliyor.')).toBeVisible();
  await newCampaign.click();
  await expectEmptyBrief();
  const row = history.locator(`[data-campaign="${sendingId}"]`);
  await expect(row).toContainText('Gönderiliyor');
  await expect(row).toContainText('Tamamlandı', { timeout: 180_000 });

  for (const { width, height } of [
    { width: 320, height: 640 },
    { width: 1000, height: 720 },
    { width: 1280, height: 400 },
  ]) {
    await page.setViewportSize({ width, height });
    if (width < 1024) {
      await page.getByRole('button', { name: 'Adımları göster' }).click();
    }
    const menu = page.getByRole(width < 1024 ? 'dialog' : 'navigation', { name: 'Adım menüsü' });
    await expect(menu.getByRole('button', { name: 'Yeni kampanya' })).toHaveCount(1);
    await expect(menu.getByText('Smart Campaign Composer')).toBeInViewport({ ratio: 1 });
    await expect(newCampaign).toBeInViewport({ ratio: 1 });
    await menu.getByRole('link', { name: 'Tümünü gör' }).scrollIntoViewIfNeeded();
    await expect(menu.getByText('Smart Campaign Composer')).toBeInViewport({ ratio: 1 });
    await expect(newCampaign).toBeInViewport({ ratio: 1 });
    await expect(newCampaign).toHaveCount(1);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    ).toBeLessThanOrEqual(0);
    if (width < 1024) {
      await newCampaign.click();
      await expect(newCampaign).toBeHidden();
      await expectEmptyBrief();
    }
  }
});
