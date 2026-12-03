import { expect, test } from '@playwright/test';
import { readCampaignId, reachContent, step, waitForMockApi } from './helpers';

interface ChannelDelivery {
  total: number;
  queued: number;
  sent: number;
  failed: number;
}

interface CompletedCampaign {
  status: string;
  sms_eligible: number;
  email_eligible: number;
  delivery: { sms: ChannelDelivery; email: ChannelDelivery };
}

test.beforeAll(async ({ request }) => waitForMockApi(request));

test('a brief becomes a completed campaign', async ({ page, request }) => {
  test.setTimeout(240_000);

  const campaignId = await readCampaignId(page, () => reachContent(page));
  await expect(page.getByText('Sahte API')).toHaveCount(0);
  await expect(step(page, 'audience').locator('dd').first()).toHaveText(/^[1-9][\d.]*$/);
  await expect(step(page, 'content').getByText('{{first_name}}')).toHaveCount(0);

  const approved = page.waitForResponse((response) => response.url().endsWith('/approve'));
  await step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' }).click();
  expect((await approved).status()).toBe(202);

  const delivery = step(page, 'delivery');
  await expect(delivery.getByText('Gönderiliyor.')).toBeVisible();
  await expect(delivery.getByText('Gönderim tamamlandı.')).toBeVisible({ timeout: 180_000 });

  const response = await request.get(`/api/campaigns/${campaignId}`);
  const campaign = (await response.json()) as CompletedCampaign;
  expect(campaign.status).toBe('completed');
  expect(campaign.delivery.sms.total).toBe(campaign.sms_eligible);
  expect(campaign.delivery.email.total).toBe(campaign.email_eligible);

  for (const [label, counts] of [
    ['SMS', campaign.delivery.sms],
    ['Email', campaign.delivery.email],
  ] as const) {
    expect(counts.queued).toBe(0);
    expect(counts.sent).toBeGreaterThan(0);
    expect(counts.sent + counts.failed).toBe(counts.total);
    const cells = delivery.getByRole('row').filter({ hasText: label }).getByRole('cell');
    const shown = [counts.total, counts.queued, counts.sent, counts.failed];
    await expect(cells).toHaveText(shown.map((count) => count.toLocaleString('tr-TR')));
  }

  const secondApproval = await request.post(`/api/campaigns/${campaignId}/approve`);
  expect(secondApproval.status()).toBe(409);
  expect(await secondApproval.json()).toEqual({ error: 'campaign_status_conflict' });
});
