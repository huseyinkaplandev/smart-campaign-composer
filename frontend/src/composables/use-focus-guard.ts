import { useEventListener, useMutationObserver } from '@vueuse/core';
import type { Ref } from 'vue';

// A request disables the button that started it, and a finished step removes
// its buttons. The browser then drops the focus to the body, so a keyboard user
// would start again from the top: the focus moves to the step instead.
export function useFocusGuard(root: Readonly<Ref<HTMLElement | null>>) {
  let guarded: { element: Element; step: HTMLElement | null } | null = null;

  function isLost(element: Element) {
    return !element.isConnected || element.matches(':disabled');
  }

  function remember(element: Element) {
    guarded = { element, step: element.closest<HTMLElement>('[data-step]') };
  }

  useEventListener(root, 'focusin', ({ target }) => {
    if (target instanceof Element) {
      remember(target);
    }
  });

  // Safari does not focus a clicked button.
  useEventListener(root, 'click', ({ target }) => {
    const button = target instanceof Element ? target.closest('button') : null;
    if (button !== null) {
      remember(button);
    }
  });

  // Runs after the DOM update that may have removed the element: only a focus
  // the user took away is forgotten.
  useEventListener(root, 'focusout', ({ target }) => {
    queueMicrotask(() => {
      if (guarded !== null && guarded.element === target && !isLost(guarded.element)) {
        guarded = null;
      }
    });
  });

  function restore() {
    const active = document.activeElement;
    const isOnPage = active !== null && active !== document.body && !isLost(active);
    if (guarded === null || isOnPage || !isLost(guarded.element)) {
      return;
    }
    const { step } = guarded;
    const target = step?.isConnected ? step : root.value?.querySelector<HTMLElement>('main');
    target?.focus({ preventScroll: true });
  }

  useMutationObserver(root, restore, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['disabled'],
  });
}
