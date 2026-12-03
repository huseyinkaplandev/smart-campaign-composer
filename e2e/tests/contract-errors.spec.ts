import { expect, test } from '@playwright/test';
import {
  readCampaignId,
  reachContent,
  step,
  submitBrief,
  useScenario,
  waitForMockApi,
} from './helpers';

// Every error here comes from the real backend, through the production build
// and the proxy. Errors the mock model cannot produce (504 timeout,
// llm_unavailable, recipient_overflow, audience_empty) are covered by the Go
// and Vitest tests.
test.beforeAll(async ({ request }) => waitForMockApi(request));

for (const { name, brief, message } of [
  { name: 'brief_empty', brief: '   ', message: 'Brief boş olamaz.' },
  {
    name: 'brief_too_long',
    brief: 'a'.repeat(2001),
    message: 'Brief en fazla 2000 karakter olabilir.',
  },
  {
    name: 'brief_invalid',
    brief: `İstanbul${String.fromCodePoint(0x07)} kampanyası`,
    message: 'Brief kabul edilmeyen karakterler içeriyor.',
  },
  {
    name: 'invalid_body',
    brief: 'a'.repeat(70_000),
    message: 'Sunucu isteği okuyamadı ya da istek çok büyük.',
  },
]) {
  test(`create: ${name}`, async ({ page }) => {
    await submitBrief(page, brief);
    await expect(step(page, 'brief').getByRole('alert')).toContainText(message);
  });
}

for (const { scenario, code, message } of [
  { scenario: 'refusal', code: 'llm_refusal', message: 'Model bu isteği yanıtlamadı.' },
  { scenario: 'max_tokens', code: 'llm_max_tokens', message: 'Modelin yanıtı yarım kaldı.' },
  { scenario: 'malformed', code: 'segment_invalid', message: 'Modelin yanıtı geçerli JSON değil.' },
  { scenario: 'unknown_city', code: 'segment_invalid', message: 'Şehir listede yok.' },
]) {
  test(`segment: ${code} (${scenario}), then a retry works`, async ({ page }) => {
    await useScenario(page, 'segment', scenario);
    await submitBrief(page);
    const alert = step(page, 'audience').getByRole('alert');
    await expect(alert).toContainText(message);

    await page.unrouteAll();
    await alert.getByRole('button', { name: 'Tekrar dene' }).click();
    await expect(step(page, 'content').getByRole('button', { name: 'İçerik üret' })).toBeVisible();
    await expect(alert).toHaveCount(0);
  });
}

test('segment: brief_needs_criteria leads back to the brief', async ({ page }) => {
  await useScenario(page, 'segment', 'too_vague');
  await submitBrief(page);
  const alert = step(page, 'audience').getByRole('alert');
  await expect(alert).toContainText('Brief kitle için fazla belirsiz.');
  await expect(alert).toContainText('sadık müşteriler');
  await alert.getByRole('button', { name: 'Brief\'i değiştir' }).click();
  await expect(step(page, 'brief').locator('textarea')).toBeEditable();
});

for (const { scenario, message } of [
  { scenario: 'invented_link', message: 'Brief\'te geçmeyen bir bağlantı var.' },
  { scenario: 'content_too_long', message: 'Metin izin verilen uzunluğu aşıyor.' },
  { scenario: 'refusal', message: 'Model bu isteği yanıtlamadı.' },
]) {
  test(`content: ${scenario}, then a retry works`, async ({ page }) => {
    await submitBrief(page);
    await useScenario(page, 'content', scenario);
    const content = step(page, 'content');
    await content.getByRole('button', { name: 'İçerik üret' }).click();
    await expect(content.getByRole('alert')).toContainText(message);

    await page.unrouteAll();
    await content.getByRole('alert').getByRole('button', { name: 'Tekrar dene' }).click();
    await expect(
      step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' })
    ).toBeVisible();
  });
}

test('content: campaign_status_conflict when another client approved first', async ({
  page,
  request,
}) => {
  const campaignId = await readCampaignId(page, () => reachContent(page));
  expect((await request.post(`/api/campaigns/${campaignId}/approve`)).status()).toBe(202);

  await step(page, 'content').getByRole('button', { name: 'İçeriği yeniden üret' }).click();
  await expect(step(page, 'content').getByRole('alert')).toContainText(
    'Kampanya bu işlem için uygun durumda değil.'
  );
  await expect(step(page, 'delivery').getByRole('status')).toBeVisible();
});

test('content: campaign_not_found offers a new campaign', async ({ page }) => {
  await submitBrief(page);
  await page.route('**/api/campaigns/*/content', (route, request) =>
    route.continue({ url: request.url().replace(/campaigns\/\d+/, 'campaigns/0') })
  );
  await step(page, 'content').getByRole('button', { name: 'İçerik üret' }).click();
  const alert = step(page, 'content').getByRole('alert');
  await expect(alert).toContainText('Bu kampanya sunucuda yok.');
  await alert.getByRole('button', { name: 'Yeni kampanya başlat' }).click();
  await expect(step(page, 'brief').locator('textarea')).toBeEditable();
});
