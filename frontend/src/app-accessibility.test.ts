import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import type { VueWrapper } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App.vue';
import { TransportError } from './api/contract';
import { createMockApi } from './api/mock-api';

enableAutoUnmount(afterEach);

// The tooltip measures itself; jsdom has no layout.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

let api: ReturnType<typeof createMockApi>;
let wrapper: VueWrapper;

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
  window.history.replaceState(null, '', '/');
  api = createMockApi({ latencyMs: 100 });
  wrapper = mount(App, { props: { api, apiMode: 'http' }, attachTo: document.body });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function findButton(label: string) {
  const button = wrapper.findAll('button').find((candidate) => candidate.text() === label);
  if (button === undefined) {
    throw new Error(`no button '${label}'`);
  }
  return button;
}

async function press(label: string) {
  const button = findButton(label);
  button.element.focus();
  await button.trigger('click');
  await settle(0);
}

async function settle(milliseconds = 500) {
  await vi.advanceTimersByTimeAsync(milliseconds);
  await flushPromises();
}

async function submitBrief(brief: string) {
  await wrapper.get('textarea').setValue(brief);
  const button = findButton('Kitle önerisi al');
  button.element.focus();
  await wrapper.get('form').trigger('submit');
  await settle(0);
}

function focusedId() {
  return document.activeElement?.id;
}

function announcement() {
  return wrapper.get('p[aria-live="polite"].sr-only').text();
}

async function pressEscape() {
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await settle(0);
}

describe('focus', () => {
  it('follows the flow and never falls to the body', async () => {
    await submitBrief('kitle');
    expect(focusedId()).toBe('step-brief');
    await settle();
    expect(focusedId()).toBe('step-audience');
    await press('İçerik üret');
    expect(focusedId()).toBe('step-content');
    await settle();
    expect(focusedId()).toBe('step-content');
    await press('Onayla ve gönder');
    expect(focusedId()).toBe('step-approval');
    await settle(300);
    expect(focusedId()).toBe('step-delivery');
  });

  it('returns to the brief when the campaign could not be created', async () => {
    await submitBrief('kitle #create:internal_error');
    await settle();
    expect(focusedId()).toBe('brief');
  });

  it('stays where the user moved it during a request', async () => {
    await submitBrief('kitle');
    const link = wrapper.get<HTMLElement>('a[href="#step-approval"]');
    link.element.focus();
    await settle();
    expect(document.activeElement).toBe(link.element);
  });

  it('goes to the textarea and back while the brief is edited', async () => {
    await submitBrief('kitle');
    await settle();
    await press('Brief\'i değiştir');
    expect(focusedId()).toBe('brief');
    await press('Vazgeç');
    expect(document.activeElement).toBe(findButton('Brief\'i değiştir').element);
  });
});

describe('Escape', () => {
  it('closes the newest toast', async () => {
    await submitBrief('kitle');
    await settle();
    expect(wrapper.findAll('.toast')).toHaveLength(1);
    await pressEscape();
    expect(wrapper.findAll('.toast')).toHaveLength(0);
  });

  it('closes an open tooltip before a toast', async () => {
    await submitBrief('kitle');
    await settle();
    const hint = wrapper.get('[data-step="approval"] [role="button"]');
    await hint.trigger('click');
    await settle(0);
    expect(hint.attributes('data-state')).not.toBe('closed');
    await hint.trigger('keydown', { key: 'Escape' });
    await settle(0);
    expect(hint.attributes('data-state')).toBe('closed');
    expect(wrapper.findAll('.toast')).toHaveLength(1);
  });
});

describe('sample data chip', () => {
  const TEXT =
    'Bu modda brief okunmaz, hep aynı örnek kural gelir, içerik birkaç hazır metin arasında döner. Gerçek üretim için anahtar gerekir.';

  it('describes itself to a screen reader while it has the focus', async () => {
    wrapper.unmount();
    vi.spyOn(api, 'getMode').mockResolvedValue({ llm_mode: 'mock' });
    wrapper = mount(App, { props: { api, apiMode: 'http' }, attachTo: document.body });
    await settle();
    const chip = wrapper.get('.mock-chip [role="button"]');
    expect(chip.attributes('tabindex')).toBe('0');
    await chip.trigger('focus');
    await settle(0);
    const description = chip.attributes('aria-describedby') ?? '';
    expect(document.getElementById(description)?.textContent).toContain(TEXT);
    await chip.trigger('keydown', { key: 'Escape' });
    await settle(0);
    expect(chip.attributes('aria-describedby')).toBeUndefined();
  });
});

describe('announcements', () => {
  it('announces the progress and then the next step', async () => {
    await submitBrief('kitle');
    expect(announcement()).toBe('Kampanya açılıyor…');
    await settle();
    expect(announcement()).toBe('Sıradaki adım: İçerik');
  });

  it('leaves a failure to its alert', async () => {
    vi.spyOn(api, 'generateSegment').mockRejectedValue(new TransportError('network'));
    await submitBrief('kitle');
    await settle();
    expect(announcement()).toBe('');
    expect(wrapper.find('[role="alert"]').exists()).toBe(true);
  });

  it('says the state of each step in its heading', () => {
    expect(wrapper.findAll('[data-step] h2').map((heading) => heading.text())).toEqual([
      'Brief, sırada',
      'Kitle, kilitli',
      'İçerik, kilitli',
      'Onay, kilitli',
      'Canlı durum, kilitli',
    ]);
  });

  it('connects the rejected brief to its error', async () => {
    await submitBrief('kitle #create:brief_invalid');
    await settle();
    const textarea = wrapper.get('textarea');
    expect(textarea.attributes('aria-invalid')).toBe('true');
    expect(textarea.attributes('aria-describedby')).toContain('brief-error');
    expect(wrapper.find('#brief-error[role="alert"]').exists()).toBe(true);
  });

  it('says in words that the brief is too long', async () => {
    await wrapper.get('textarea').setValue('a'.repeat(5000));
    expect(wrapper.get('#brief-count').text()).toContain('(sınır aşıldı)');
  });
});
