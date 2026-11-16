import { afterEach } from 'vitest';
import { cleanup } from '@testing-library/svelte';
Object.assign(HTMLElement.prototype, {
  showPopover() {},
  hidePopover() {},
  scrollIntoView() {},
  checkVisibility() {
    return true;
  },
  getAnimations() {
    return [];
  },
});
Object.assign(Element.prototype, {
  getAnimations() {
    return [];
  },
});
Object.assign(document, { elementFromPoint: () => null, elementsFromPoint: () => [] });
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
window.matchMedia = (query: string) => ({
  matches: false,
  media: query,
  onchange: null,
  addListener() {},
  removeListener() {},
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent: () => true,
});
document.head.append(
  Object.assign(document.createElement('style'), {
    textContent: '[popover] { display: block !important }',
  }),
);
afterEach(cleanup);
