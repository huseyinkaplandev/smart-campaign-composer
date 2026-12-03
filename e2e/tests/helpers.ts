import { expect } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';

export const BRIEF =
  'İstanbul\'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder.';

// Waits for the api behind the web proxy. Only mock mode answers 400 here; the
// real mode answers 404, so no test can reach the real model.
export async function waitForMockApi(request: APIRequestContext) {
  await expect(async () => {
    const response = await request.post('/api/campaigns/0/content', {
      headers: { 'X-LLM-Mock-Scenario': 'no_such_scenario' },
    });
    expect(response.status(), 'the api must run in mock mode behind the proxy').toBe(400);
    expect(await response.json()).toEqual({ error: 'unknown_mock_scenario' });
  }).toPass({ timeout: 60_000 });
}

export function step(page: Page, name: 'brief' | 'audience' | 'content' | 'approval' | 'delivery') {
  return page.locator(`[data-step="${name}"]`);
}

export async function submitBrief(page: Page, brief = BRIEF) {
  await page.goto('/');
  await step(page, 'brief').locator('textarea').fill(brief);
  await step(page, 'brief').getByRole('button', { name: 'Kitle önerisi al' }).click();
}

export async function reachContent(page: Page) {
  await submitBrief(page);
  await step(page, 'content').getByRole('button', { name: 'İçerik üret', exact: true }).click();
  await expect(step(page, 'approval').getByRole('button', { name: 'Onayla ve gönder' })).toBeVisible();
}

export async function useScenario(page: Page, endpoint: 'segment' | 'content', scenario: string) {
  await page.route(`**/api/campaigns/*/${endpoint}`, (route, request) =>
    route.continue({ headers: { ...request.headers(), 'x-llm-mock-scenario': scenario } })
  );
}

export async function readCampaignId(page: Page, action: () => Promise<void>) {
  const created = page.waitForResponse(
    (response) =>
      response.request().method() === 'POST' && response.url().endsWith('/api/campaigns')
  );
  await action();
  const body: unknown = await (await created).json();
  expect(body).toMatchObject({ id: expect.any(Number), status: 'draft' });
  return (body as { id: number }).id;
}
