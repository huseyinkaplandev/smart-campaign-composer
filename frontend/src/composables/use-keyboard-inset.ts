import { useEventListener } from '@vueuse/core';

// A smaller difference is the address bar of the browser.
const MIN_KEYBOARD_HEIGHT = 100;

// The on-screen keyboard of iOS covers the page without resizing it. CSS gets
// the covered height, so the fixed elements can stay above it.
export function useKeyboardInset() {
  const viewport = window.visualViewport;
  const root = document.documentElement;

  function update() {
    // A zoomed page has a smaller visual viewport without a keyboard.
    if (viewport === null || viewport === undefined || viewport.scale > 1.01) {
      return;
    }
    const isOpen = root.clientHeight - viewport.height > MIN_KEYBOARD_HEIGHT;
    const inset = isOpen ? root.clientHeight - viewport.height - viewport.offsetTop : 0;
    root.toggleAttribute('data-keyboard-open', isOpen);
    root.style.setProperty('--keyboard-inset', `${Math.max(0, Math.round(inset))}px`);
  }

  useEventListener(viewport, ['resize', 'scroll'], update);
}
