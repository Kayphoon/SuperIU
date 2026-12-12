/// <reference lib="dom" />
// Sandboxed preload for untrusted pages. Nothing is exposed to the page's main world.
const { ipcRenderer, webFrame } = require('electron') as typeof import('electron');
const channel: typeof import('./ipc.js').PICKER_CHANNEL = 'superiu:preview-picker';
let overlay: HTMLDivElement | null = null;
let highlight: HTMLDivElement;

function stop(): void {
  overlay?.remove();
  overlay = null;
}

ipcRenderer.on(channel, (_event, enabled: boolean) => {
  stop();
  if (!enabled) return;
  overlay = document.createElement('div');
  overlay.style.cssText = 'all:initial;position:fixed;inset:0;z-index:2147483647;cursor:crosshair';
  highlight = document.createElement('div');
  highlight.style.cssText = 'position:fixed;pointer-events:none;outline:2px solid #1478ff;background:#1478ff21;border-radius:3px;display:none';
  overlay.attachShadow({ mode: 'closed' }).append(highlight);
  document.documentElement.append(overlay);
});

function targetAt(event: MouseEvent): Element | null {
  const target = document.elementsFromPoint(event.clientX, event.clientY).find(node => node !== overlay);
  // Selecting an icon or a span inside a control should identify the control.
  return target?.closest('button,a[href],[role="button"],[role="link"]') ?? target ?? null;
}

window.addEventListener('pointermove', (event) => {
  if (!overlay || !event.isTrusted) return;
  event.stopImmediatePropagation();
  const rect = targetAt(event)?.getBoundingClientRect();
  if (!rect) return;
  Object.assign(highlight.style, {
    display: 'block', left: `${rect.left}px`, top: `${rect.top}px`,
    width: `${rect.width}px`, height: `${rect.height}px`
  });
}, true);

function selectorFor(element: Element): string {
  const parts: string[] = [];
  for (let node: Element | null = element; node && parts.length < 4; node = node.parentElement) {
    if (node.id) {
      parts.unshift(`#${CSS.escape(node.id)}`);
      break;
    }
    let part = CSS.escape(node.localName);
    for (const name of Array.from(node.classList).slice(0, 2)) part += `.${CSS.escape(name)}`;
    const siblings = Array.from(node.parentElement?.children ?? []).filter(el => el.localName === node!.localName);
    if (siblings.length > 1) part += `:nth-of-type(${siblings.indexOf(node) + 1})`;
    parts.unshift(part);
    if (document.querySelectorAll(parts.join(' > ')).length === 1) break;
  }
  return parts.join(' > ').slice(-256);
}

// React's development metadata lives in the page world. Only pass trusted mouse coordinates.
function reactSource(x: number, y: number): string {
  let node = document.elementFromPoint(x, y);
  node = node?.closest('button,a[href],[role="button"],[role="link"]') ?? node;
  while (node) {
    const key = Object.keys(node).find(name => name.startsWith('__reactFiber$'));
    if (key) {
      const fiber = (node as unknown as Record<string, { _debugSource?: { fileName: string; lineNumber: number } }>)[key];
      const source = fiber?._debugSource;
      if (source?.fileName) return `${source.fileName}:${source.lineNumber}`.slice(-512);
    }
    node = node.parentElement;
  }
  return '';
}

for (const type of ['pointerdown', 'pointerup', 'mousedown', 'mouseup', 'contextmenu', 'auxclick']) {
  window.addEventListener(type, event => {
    if (!overlay) return;
    event.preventDefault();
    event.stopImmediatePropagation();
  }, true);
}

window.addEventListener('click', async event => {
  if (!overlay || !event.isTrusted) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  const node = targetAt(event);
  if (!node) return;
  stop();
  const editable = node.matches('input,textarea,select') || node.closest('[contenteditable]')
    || node.querySelector('input,textarea,select,[contenteditable]');
  const text = !editable && node instanceof HTMLElement ? node.innerText : '';
  const label = (node.getAttribute('aria-label') || node.getAttribute('alt') || text).slice(0, 100);
  const selector = selectorFor(node);
  const source = node.closest('[data-superiu-source]')?.getAttribute('data-superiu-source')?.slice(-512)
    || await webFrame.executeJavaScript(`(${reactSource})(${event.clientX},${event.clientY})`).catch(() => '');
  ipcRenderer.send(channel, { tag: node.localName, selector, label, source });
}, true);

window.addEventListener('keydown', event => {
  if (!overlay || !event.isTrusted) return;
  if (event.key !== 'Escape' && event.key !== 'Enter' && event.key !== ' ') return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (event.key === 'Escape') {
    stop();
    ipcRenderer.send(channel, null);
  }
}, true);
