import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import type { VueWrapper } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App.vue';
import { ApiError, TransportError } from './api/contract';
import type {
  ApiErrorBody,
  Campaign,
  CampaignApi,
  ContentResponse,
  RecentCampaign,
  SegmentResponse,
} from './api/contract';

enableAutoUnmount(afterEach);

const segment: SegmentResponse = {
  campaign_id: 1,
  status: 'audience_ready',
  rule: { all: [{ anything: ['the', 'backend', 1] }] },
  unsupported_criteria: ['son açılan e-posta'],
  matched: 1842,
  sms_eligible: 611,
  email_eligible: 734,
};

const content: ContentResponse = {
  campaign_id: 1,
  status: 'content_ready',
  sms: { body: 'SMS metni' },
  email: { subject: 'Konu metni', preheader: 'Ön başlık metni', body: 'Gövde metni' },
};

function campaignWith(overrides: Partial<Campaign>): Campaign {
  return {
    id: 1,
    brief: 'kitle',
    status: 'content_ready',
    rule: segment.rule,
    unsupported_criteria: segment.unsupported_criteria,
    matched: segment.matched,
    sms_eligible: segment.sms_eligible,
    email_eligible: segment.email_eligible,
    content: { sms: content.sms, email: content.email },
    delivery: null,
    ...overrides,
  };
}

function deliveryOf(sent: number, queued: number) {
  const channel = { total: sent + queued, queued, sent, failed: 0 };
  return { sms: channel, email: channel };
}

function createStubApi() {
  return {
    getMode: vi.fn<CampaignApi['getMode']>(async () => ({ llm_mode: 'claude' })),
    listRecentCampaigns: vi.fn<CampaignApi['listRecentCampaigns']>(async () => ({
      campaigns: [],
    })),
    createCampaign: vi.fn<CampaignApi['createCampaign']>(async () => ({ id: 1, status: 'draft' })),
    generateSegment: vi.fn<CampaignApi['generateSegment']>(async () => segment),
    generateContent: vi.fn<CampaignApi['generateContent']>(async () => content),
    approveCampaign: vi.fn<CampaignApi['approveCampaign']>(async () => ({
      campaign_id: 1,
      status: 'sending',
    })),
    getCampaign: vi.fn<CampaignApi['getCampaign']>(async () =>
      campaignWith({ status: 'sending', delivery: deliveryOf(0, 100) })
    ),
  };
}

let api: ReturnType<typeof createStubApi>;
let wrapper: VueWrapper;

beforeEach(() => {
  vi.useFakeTimers();
  window.history.replaceState(null, '', '/');
  api = createStubApi();
  wrapper = mount(App, { props: { api, apiMode: 'http' } });
});

afterEach(() => {
  vi.useRealTimers();
});

function step(name: string) {
  return wrapper.get(`[data-step="${name}"]`);
}

function findButton(label: string) {
  return wrapper.findAll('button').find((button) => button.text() === label);
}

async function click(label: string) {
  const button = findButton(label);
  if (button === undefined) {
    throw new Error(`no button '${label}'`);
  }
  await button.trigger('click');
  await flushPromises();
}

async function submitBrief(brief = 'kitle') {
  await wrapper.get('textarea').setValue(brief);
  await wrapper.get('form').trigger('submit');
  await flushPromises();
}

async function reachContent() {
  await submitBrief();
  await click('İçerik üret');
}

function apiError(status: number, body: ApiErrorBody) {
  return new ApiError(status, body);
}

describe('campaign flow', () => {
  it('starts at the brief with the later steps locked', () => {
    expect(wrapper.get('h1').text()).toBe('Smart Campaign Composer');
    expect(step('audience').classes()).toContain('step--locked');
    expect(step('delivery').classes()).toContain('step--locked');
    expect(wrapper.text()).not.toContain('Sahte API');
  });

  it('marks the mock API', async () => {
    await wrapper.setProps({ apiMode: 'mock' });
    expect(wrapper.text()).toContain('Sahte API');
  });

  it('proposes an audience from the brief', async () => {
    await submitBrief('sepetini terk edenler');
    expect(api.createCampaign).toHaveBeenCalledWith('sepetini terk edenler');
    expect(api.generateSegment).toHaveBeenCalledWith(1);
    const text = step('audience').text();
    expect(text).toContain('1.842');
    expect(text).toContain('611');
    expect(text).toContain('734');
    expect(text).toContain('son açılan e-posta');
    expect(step('audience').get('pre').text()).toBe(JSON.stringify(segment.rule, null, 2));
    expect(step('approval').classes()).toContain('step--locked');
  });

  it('shows the rule as text, never as markup', async () => {
    api.generateSegment.mockResolvedValue({ ...segment, rule: { name: '<b id="x">x</b>' } });
    await submitBrief();
    expect(wrapper.find('#x').exists()).toBe(false);
    expect(step('audience').get('pre').text()).toContain('<b id=');
  });

  it('shows the generated content with the SMS information and regenerates it', async () => {
    await reachContent();
    const text = step('content').text();
    expect(text).toContain('SMS metni');
    expect(text).toContain('9 karakter, GSM-7, 1 SMS');
    expect(text).toContain('Konu metni');
    expect(text).toContain('Ön başlık metni');
    expect(text).toContain('Gövde metni');
    expect(step('content').find('textarea, input').exists()).toBe(false);

    api.generateContent.mockResolvedValue({ ...content, sms: { body: 'Yeni metin' } });
    await click('İçeriği yeniden üret');
    expect(step('content').text()).toContain('Yeni metin');
  });

  it('previews the placeholders with an example and counts the template', async () => {
    api.generateContent.mockResolvedValue({
      ...content,
      sms: { body: 'Merhaba {{first_name}}' },
    });
    await reachContent();
    const text = step('content').text();
    expect(text).toContain('Merhaba Ayşe');
    expect(text).not.toContain('{{');
    expect(text).toContain('Şablon: 22 karakter');
    expect(step('content').text()).toContain('Karakter sayısı hakkında');
    expect(step('content').text()).toContain('örnek bilgiler');
  });

  it('drops the content when the audience is proposed again', async () => {
    await reachContent();
    await click('Kitleyi yeniden öner');
    expect(step('content').text()).not.toContain('SMS metni');
    expect(step('approval').classes()).toContain('step--locked');
  });

  it('polls every 2 seconds after approval and stops when completed', async () => {
    await reachContent();
    await click('Onayla ve gönder');
    expect(api.approveCampaign).toHaveBeenCalledTimes(1);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
    expect(findButton('Onayla ve gönder')).toBeUndefined();
    expect(findButton('İçeriği yeniden üret')).toBeUndefined();
    expect(findButton('Kitleyi yeniden öner')).toBeUndefined();

    await vi.advanceTimersByTimeAsync(1999);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await vi.advanceTimersByTimeAsync(1);
    expect(api.getCampaign).toHaveBeenCalledTimes(2);
    expect(step('delivery').text()).toContain('Gönderim tamamlandı');
    const cells = step('delivery').findAll('tbody tr')[0]!.findAll('td');
    expect(cells.map((cell) => cell.text())).toEqual(['100', '0', '100', '0']);

    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(2);
  });

  it('does not count the delivery of a failed campaign as a done step', async () => {
    api.getCampaign.mockResolvedValue(campaignWith({ status: 'failed', delivery: deliveryOf(0, 0) }));
    await reachContent();
    await click('Onayla ve gönder');
    await flushPromises();
    expect(step('delivery').classes()).toContain('step--failed');
    expect(wrapper.get('aside').text()).toContain('4 / 5 adım tamam');
  });

  it('stops polling when the campaign failed', async () => {
    api.getCampaign.mockResolvedValue(campaignWith({ status: 'failed', delivery: deliveryOf(0, 0) }));
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').text()).toContain('Gönderim başarısız');
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
  });

  it('shows a spinner while the campaign is being sent', async () => {
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').find('.status svg.spinner').exists()).toBe(true);
  });

  it('stops polling when the page is closed', async () => {
    await reachContent();
    await click('Onayla ve gönder');
    wrapper.unmount();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
  });

  it('disables the buttons while a request runs', async () => {
    await submitBrief();
    api.generateContent.mockReturnValue(new Promise(() => {}));
    await click('İçerik üret');
    expect(wrapper.findAll('button').every((button) => button.attributes('disabled') === '')).toBe(
      true
    );
    expect(step('content').attributes('aria-busy')).toBe('true');
    expect(step('content').text()).toContain('yazıyor');
  });

  it('keeps the audience on the page while it is generated again', async () => {
    await submitBrief();
    api.generateSegment.mockReturnValue(new Promise(() => {}));
    await click('Kitleyi yeniden öner');
    expect(step('audience').get('.metrics').isVisible()).toBe(true);
    expect(step('audience').get('.actions').text()).toContain('öneriyor');
  });

  it('starts a new campaign after delivery', async () => {
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').find('button').exists()).toBe(false);
    await click('Yeni kampanya');
    expect(wrapper.get('textarea').element.value).toBe('');
    expect(step('audience').classes()).toContain('step--locked');
  });
});

describe('the new campaign button of the menu', () => {
  function newCampaignButton() {
    return wrapper.get('nav .new-campaign');
  }

  async function expectEmptyBrief() {
    await newCampaignButton().trigger('click');
    await flushPromises();
    expect(window.location.search).toBe('');
    expect(wrapper.get('textarea').element.value).toBe('');
    expect(step('audience').classes()).toContain('step--locked');
  }

  it('is the only one on the page', async () => {
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').text()).toContain('Gönderim tamamlandı.');
    expect(
      wrapper.findAll('button').filter((button) => button.text() === 'Yeni kampanya')
    ).toHaveLength(1);
    expect(wrapper.find('header').exists()).toBe(false);
  });

  it('empties an unsent brief', async () => {
    await wrapper.get('textarea').setValue('yarım brief');
    await expectEmptyBrief();
  });

  it('leaves a draft with an audience', async () => {
    await submitBrief();
    await expectEmptyBrief();
  });

  it('leaves a draft with content, also while its brief is edited', async () => {
    await reachContent();
    await click('Brief\'i değiştir');
    await expectEmptyBrief();
  });

  it('stops following a delivery without any other request', async () => {
    await reachContent();
    await click('Onayla ve gönder');
    api.getCampaign.mockClear();
    await expectEmptyBrief();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(api.getCampaign).not.toHaveBeenCalled();
  });

  it('leaves the list of campaigns', async () => {
    await submitBrief();
    api.listRecentCampaigns.mockResolvedValue({ campaigns: [] });
    window.history.pushState(null, '', '/?campaign=1&view=campaigns');
    window.dispatchEvent(new PopStateEvent('popstate'));
    await flushPromises();
    expect(wrapper.find('[data-step]').exists()).toBe(false);
    await expectEmptyBrief();
  });

  it('waits for a running request', async () => {
    api.createCampaign.mockReturnValue(new Promise(() => {}));
    await submitBrief();
    expect(newCampaignButton().attributes('disabled')).toBeDefined();
  });
});

describe('brief editing', () => {
  it('opens a new campaign for a changed brief', async () => {
    await reachContent();
    await click('Brief\'i değiştir');
    expect(wrapper.get('textarea').element.value).toBe('kitle');
    expect(step('approval').classes()).toContain('step--locked');
    api.createCampaign.mockResolvedValue({ id: 2, status: 'draft' });
    await submitBrief('yeni brief');
    expect(api.createCampaign).toHaveBeenLastCalledWith('yeni brief');
    expect(api.generateSegment).toHaveBeenLastCalledWith(2);
    expect(step('content').text()).not.toContain('SMS metni');
  });

  it('keeps the campaign when editing is cancelled', async () => {
    await reachContent();
    await click('Brief\'i değiştir');
    await click('Vazgeç');
    expect(step('content').text()).toContain('SMS metni');
    expect(api.createCampaign).toHaveBeenCalledTimes(1);
  });
});

describe('errors', () => {
  it('shows a wrong input at the brief and keeps the text', async () => {
    api.createCampaign.mockRejectedValue(apiError(422, { error: 'brief_too_long' }));
    await submitBrief('uzun');
    expect(step('brief').get('[role="alert"]').text()).toContain('Girdi hatalı');
    expect(wrapper.get('textarea').element.value).toBe('uzun');
    expect(api.generateSegment).not.toHaveBeenCalled();
  });

  it('asks for criteria and keeps saying so while the brief is edited', async () => {
    api.generateSegment.mockRejectedValue(
      apiError(422, {
        error: 'brief_needs_criteria',
        reason: 'too_vague',
        unsupported_criteria: ['sadık müşteriler'],
      })
    );
    await submitBrief();
    expect(step('audience').get('[role="alert"]').text()).toContain('Kriter eksik');
    expect(step('audience').text()).toContain('sadık müşteriler');
    await step('audience').get('[role="alert"] button').trigger('click');
    expect(wrapper.find('textarea').exists()).toBe(true);
    expect(step('brief').get('[role="alert"]').text()).toContain('Kriter eksik');
  });

  it('retries the segment after a model error on the same campaign', async () => {
    api.generateSegment.mockRejectedValueOnce(apiError(422, { error: 'segment_invalid', errors: [
      { path: '$.all[0]', code: 'unknown_city', message: 'city is not in the list' },
    ] }));
    await submitBrief();
    expect(step('audience').get('[role="alert"]').text()).toContain('unknown_city');
    await click('Tekrar dene');
    expect(api.createCampaign).toHaveBeenCalledTimes(1);
    expect(step('audience').text()).toContain('1.842');
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
  });

  it('keeps the previous content when regeneration fails', async () => {
    await reachContent();
    api.generateContent.mockRejectedValue(
      apiError(422, {
        error: 'content_invalid',
        errors: [{ path: '$.sms.body', code: 'too_long', message: '172 of 160' }],
      })
    );
    await click('İçeriği yeniden üret');
    expect(step('content').text()).toContain('Metin izin verilen uzunluğu aşıyor.');
    expect(step('content').text()).not.toContain('172 of 160');
    expect(step('content').text()).toContain('SMS metni');
  });

  it('offers to regenerate the content when recipients overflow', async () => {
    api.approveCampaign.mockRejectedValue(
      apiError(422, { error: 'recipient_overflow', overflow_count: 12 })
    );
    await reachContent();
    await click('Onayla ve gönder');
    const alert = step('approval').get('[role="alert"]');
    expect(alert.text()).toContain('12 alıcıda');
    await alert.get('button').trigger('click');
    await flushPromises();
    expect(api.generateContent).toHaveBeenCalledTimes(2);
  });

  it('reads the campaign again after a conflict and follows a running delivery', async () => {
    api.approveCampaign.mockRejectedValue(apiError(409, { error: 'campaign_status_conflict' }));
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('approval').get('[role="alert"]').text()).toContain('uygun durumda değil');
    expect(step('delivery').text()).toContain('Gönderiliyor');
    const callsBefore = api.getCampaign.mock.calls.length;
    await vi.advanceTimersByTimeAsync(2000);
    expect(api.getCampaign.mock.calls.length).toBe(callsBefore + 1);
  });

  it('recovers when the approval succeeded but its response was lost', async () => {
    api.approveCampaign.mockRejectedValue(new TransportError('timeout'));
    await reachContent();
    await click('Onayla ve gönder');
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
    expect(step('delivery').text()).toContain('Gönderiliyor');
    expect(api.approveCampaign).toHaveBeenCalledTimes(1);
  });

  it('keeps the approval open when it really failed', async () => {
    api.approveCampaign.mockRejectedValue(new TransportError('network'));
    api.getCampaign.mockResolvedValue(campaignWith({ status: 'content_ready' }));
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('approval').get('[role="alert"]').text()).toContain('bağlanılamadı');
    expect(findButton('Onayla ve gönder')).toBeDefined();
  });

  it('keeps polling through a temporary error', async () => {
    api.getCampaign.mockRejectedValueOnce(apiError(500, { error: 'internal_error' }));
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').get('[role="alert"]').text()).toContain('yeniden deneniyor');
    await vi.advanceTimersByTimeAsync(2000);
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);
    expect(step('delivery').find('table').exists()).toBe(true);
  });

  it('stops polling and offers a fresh start when the campaign is gone', async () => {
    api.getCampaign.mockRejectedValue(apiError(404, { error: 'campaign_not_found' }));
    await reachContent();
    await click('Onayla ve gönder');
    expect(step('delivery').get('[role="alert"]').text()).toContain('Kampanya bulunamadı');
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
    await click('Yeni kampanya başlat');
    expect(wrapper.get('textarea').element.value).toBe('kitle');
  });
});

describe('model mode', () => {

  it('shows a chip beside the product name in mock mode', async () => {
    api.getMode.mockResolvedValue({ llm_mode: 'mock' });
    wrapper = mount(App, { props: { api, apiMode: 'http' } });
    await flushPromises();
    expect(wrapper.get('nav .brand .mock-chip [role="button"]').text()).toContain('Örnek veri');
  });

  it('shows no chip in claude mode', async () => {
    await flushPromises();
    expect(wrapper.find('.mock-chip').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('Örnek veri');
  });

  it('shows no chip while the mode is unknown', async () => {
    api.getMode.mockRejectedValue(new TransportError('network'));
    wrapper = mount(App, { props: { api, apiMode: 'http' } });
    await flushPromises();
    expect(wrapper.find('.mock-chip').exists()).toBe(false);
    expect(wrapper.text()).not.toContain('Örnek veri');
  });
});

describe('campaign address', () => {
  async function mountAt(address: string) {
    window.history.replaceState(null, '', address);
    wrapper = mount(App, { props: { api, apiMode: 'http' } });
    await flushPromises();
  }

  it('puts the campaign into the address and a new campaign takes it out', async () => {
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await reachContent();
    expect(window.location.search).toBe('?campaign=1');
    await click('Onayla ve gönder');
    await click('Yeni kampanya');
    expect(window.location.search).toBe('');
  });

  it('opens the campaign of the address and keeps following its delivery', async () => {
    await mountAt('/?campaign=7');
    expect(api.getCampaign).toHaveBeenCalledWith(7);
    expect(step('delivery').text()).toContain('Gönderiliyor.');
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await vi.advanceTimersByTimeAsync(2000);
    expect(step('delivery').text()).toContain('Gönderim tamamlandı.');
  });

  it('does not announce a delivery that ended before the page was opened', async () => {
    api.getCampaign.mockResolvedValue(
      campaignWith({ status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await mountAt('/?campaign=7');
    expect(step('delivery').text()).toContain('Gönderim tamamlandı.');
    expect(wrapper.find('.toast').exists()).toBe(false);
  });

  it.each(['0', '-1', '1.5', '1e3', 'x', '', '9007199254740993'])(
    'starts empty for the id "%s"',
    async (campaignId) => {
      await mountAt(`/?campaign=${campaignId}`);
      expect(api.getCampaign).not.toHaveBeenCalled();
      expect(wrapper.find('textarea').exists()).toBe(true);
    }
  );

  it('offers a new campaign when the campaign does not exist', async () => {
    api.getCampaign.mockRejectedValue(apiError(404, { error: 'campaign_not_found' }));
    await mountAt('/?campaign=7');
    expect(step('brief').text()).toContain('Bu kampanya sunucuda yok.');
    await click('Yeni kampanya başlat');
    expect(window.location.search).toBe('');
    expect(step('brief').find('[role="alert"]').exists()).toBe(false);
  });

  it('can retry when the campaign could not be read', async () => {
    api.getCampaign.mockRejectedValueOnce(new TransportError('network'));
    await mountAt('/?campaign=7');
    expect(step('brief').get('textarea').attributes('aria-invalid')).toBe('false');
    await click('Tekrar dene');
    expect(step('delivery').text()).toContain('Gönderiliyor.');
  });
});

describe('recent campaigns', () => {
  function recentWith(overrides: Partial<RecentCampaign>): RecentCampaign {
    return {
      id: 7,
      brief_start: 'eski brief',
      status: 'completed',
      created_at: '2026-12-03T10:00:00Z',
      delivery: deliveryOf(100, 0),
      ...overrides,
    };
  }

  async function mountWith(...campaigns: RecentCampaign[]) {
    wrapper.unmount();
    api.listRecentCampaigns.mockResolvedValue({ campaigns });
    wrapper = mount(App, { props: { api, apiMode: 'http' } });
    await flushPromises();
  }

  it('stays hidden without campaigns', async () => {
    await mountWith();
    expect(wrapper.find('.history').exists()).toBe(false);
  });

  it('shows the start of the brief, the status and the sent messages', async () => {
    const failed = { total: 10, queued: 0, sent: 7, failed: 3 };
    await mountWith(
      recentWith({ id: 8, status: 'draft', delivery: null }),
      recentWith({ delivery: { sms: failed, email: { ...failed, sent: 10, failed: 0 } } })
    );
    const menuRows = wrapper.findAll('.history__row').map((row) => row.text());
    expect(menuRows).toEqual(['eski briefTaslak', 'eski briefTamamlandı']);

    await wrapper.get('.history__all').trigger('click');
    const [draft, completed] = wrapper.findAll('.all__row').map((row) => row.text());
    expect(draft).toContain('Taslak');
    expect(draft).toContain('Henüz gönderilmedi');
    expect(completed).toContain('eski brief');
    expect(completed).toContain('Tamamlandı');
    expect(completed).toContain('SMS 7 / 10, Email 10 / 10 gönderildi, 3 başarısız');
  });

  it('shows five campaigns in the menu and all of them in the list', async () => {
    await mountWith(...[17, 16, 15, 14, 13, 12].map((id) => recentWith({ id })));
    const menuIds = wrapper.findAll('.history__row').map((row) => row.attributes('data-campaign'));
    expect(menuIds).toEqual(['17', '16', '15', '14', '13']);

    await wrapper.get('.history__all').trigger('click');
    expect(wrapper.findAll('.all__row')).toHaveLength(6);
    expect(wrapper.find('[data-step]').exists()).toBe(false);
    expect(window.location.search).toBe('?view=campaigns');
  });

  it('opens the list from the address and a campaign from the list', async () => {
    window.history.replaceState(null, '', '/?view=campaigns');
    await mountWith(recentWith({}));
    api.getCampaign.mockResolvedValue(
      campaignWith({ id: 7, status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await wrapper.get('.all__row').trigger('click');
    await flushPromises();
    expect(window.location.search).toBe('?campaign=7');
    expect(step('delivery').text()).toContain('Gönderim tamamlandı.');
  });

  it('goes back from the list to the campaign that is open', async () => {
    await mountWith(recentWith({}));
    await reachContent();
    await wrapper.get('.history__all').trigger('click');
    expect(window.location.search).toBe('?campaign=1&view=campaigns');
    await click('Kampanyaya dön');
    expect(window.location.search).toBe('?campaign=1');
    expect(step('content').text()).toContain('SMS metni');
    expect(api.getCampaign).not.toHaveBeenCalled();
  });

  it('goes back from the list to an unsent brief', async () => {
    await mountWith(recentWith({}));
    await wrapper.get('textarea').setValue('yarım brief');
    await wrapper.get('.history__all').trigger('click');
    await click('Brief\'e dön');
    expect(wrapper.get('textarea').element.value).toBe('yarım brief');
  });

  it('follows the back and forward buttons of the browser', async () => {
    await mountWith(recentWith({}));
    api.getCampaign.mockResolvedValue(campaignWith({ id: 9 }));
    window.history.pushState(null, '', '/?campaign=9&view=campaigns');
    window.dispatchEvent(new PopStateEvent('popstate'));
    await flushPromises();
    expect(api.getCampaign).toHaveBeenCalledWith(9);
    expect(wrapper.findAll('.all__row')).toHaveLength(1);

    window.history.replaceState(null, '', '/');
    window.dispatchEvent(new PopStateEvent('popstate'));
    await flushPromises();
    expect(wrapper.find('textarea').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('SMS metni');
  });

  it('opens the clicked campaign and writes it into the address', async () => {
    await mountWith(recentWith({}));
    api.getCampaign.mockResolvedValue(
      campaignWith({ id: 7, status: 'completed', delivery: deliveryOf(100, 0) })
    );
    await wrapper.get('.history__row').trigger('click');
    await flushPromises();
    expect(api.getCampaign).toHaveBeenCalledWith(7);
    expect(window.location.search).toBe('?campaign=7');
    expect(step('delivery').text()).toContain('Gönderim tamamlandı.');
    expect(wrapper.get('.history__row').attributes('aria-current')).toBe('true');
  });

  it('is read again when a campaign is created and when its status changes', async () => {
    await mountWith();
    api.listRecentCampaigns.mockClear();
    await submitBrief();
    expect(api.listRecentCampaigns).toHaveBeenCalledTimes(2);
  });

  it('follows a campaign that is being sent in the background', async () => {
    await mountWith(recentWith({ status: 'sending', delivery: deliveryOf(40, 60) }));
    api.listRecentCampaigns.mockResolvedValue({ campaigns: [recentWith({})] });
    await vi.advanceTimersByTimeAsync(2000);
    expect(wrapper.get('.history__row').text()).toContain('Tamamlandı');
    api.listRecentCampaigns.mockClear();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(api.listRecentCampaigns).not.toHaveBeenCalled();
  });

  it('disables the rows while a request runs', async () => {
    await mountWith(recentWith({}));
    api.createCampaign.mockReturnValue(new Promise(() => {}));
    await submitBrief();
    expect(wrapper.get('.history__row').attributes('disabled')).toBeDefined();
  });

  it('says so when the list cannot be read and keeps the last one', async () => {
    await mountWith(recentWith({}));
    api.listRecentCampaigns.mockRejectedValue(new TransportError('network'));
    await submitBrief();
    expect(wrapper.get('.history').text()).toContain('Liste şu an güncellenemiyor.');
    expect(wrapper.findAll('.history__row')).toHaveLength(1);
  });
});
