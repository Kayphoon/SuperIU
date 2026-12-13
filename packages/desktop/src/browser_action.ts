/// <reference lib="dom" />
import type { BrowserAction } from '@agent/core';
import type { WebContents } from 'electron';

// Runs in a separate Chromium world. The page cannot replace the DOM methods
// or change which node a ref identifies. Navigation discards this world's map.
function interact({ action, ref, text }: BrowserAction, revision: number): string {
  const state = window as Window & { controls?: Map<string, HTMLElement>; revision?: number };
  if (state.revision !== revision) {
    state.controls = undefined;
    state.revision = revision;
  }
  const sensitive = 'input[type=password i],input[type=file i],[autocomplete*="password" i],[autocomplete*="cc-" i],[autocomplete="one-time-code" i]';
  const blocked = (node: HTMLElement) => node.matches(':disabled,[aria-disabled="true"]')
    || node.closest('[inert],[contenteditable]') || node.matches(sensitive)
    || (node instanceof HTMLLabelElement && node.control?.matches(sensitive));
  const visible = (node: HTMLElement) => node.checkVisibility({ opacityProperty: true, visibilityProperty: true })
    && node.getClientRects().length > 0;
  if (action === 'snapshot') {
    const controls = state.controls = new Map<string, HTMLElement>();
    const lines = [`Untrusted preview ${location.pathname.slice(0, 160)}`];
    const prefix = crypto.randomUUID().slice(0, 8);
    const nodes = document.querySelectorAll<HTMLElement>('button,a[href],input,textarea,select,[role="button"],[role="link"]');
    for (const node of Array.from(nodes)) {
      if (blocked(node) || !visible(node)) continue;
      const id = `${prefix}-${controls.size + 1}`;
      controls.set(id, node);
      const field = node instanceof HTMLInputElement || node instanceof HTMLTextAreaElement || node instanceof HTMLSelectElement;
      const label = node.getAttribute('aria-label') || (field ? node.labels?.[0]?.innerText || node.getAttribute('placeholder') || node.name : node.innerText);
      const kind = node instanceof HTMLInputElement ? node.type : node.getAttribute('role') || node.localName;
      const options = node instanceof HTMLSelectElement ? Array.from(node.options, o => o.label).join(' | ').slice(0, 180) : '';
      const checked = node.matches('input[type=checkbox],input[type=radio]') ? ` checked=${node.matches(':checked')}` : '';
      lines.push(`[${id}] ${kind} ${JSON.stringify((label || '').slice(0, 100))}${checked} ${options}`);
      if (controls.size === 60) { lines.push('Control limit reached'); break; }
    }
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let content = '';
    while (content.length < 1600 && walker.nextNode()) {
      const parent = walker.currentNode.parentElement;
      if (!parent || parent.closest('input,textarea,select,script,style,[contenteditable]') || !visible(parent)) continue;
      const value = walker.currentNode.textContent?.trim();
      if (value) content += ' ' + value.slice(0, 400);
    }
    return [...lines, content].join('\n').slice(0, 9500);
  }
  if (action === 'scroll' && (text === 'up' || text === 'down')) {
    window.scrollBy(0, innerHeight * (text === 'up' ? -0.8 : 0.8));
    return `Scrolled ${text}`;
  }
  const node = ref && state.controls?.get(ref);
  if (!node || !node.isConnected || blocked(node) || !visible(node)) return 'Control unavailable. Take a fresh snapshot.';
  node.scrollIntoView({ block: 'center', behavior: 'instant' });
  const rect = node.getBoundingClientRect();
  const top = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
  if (!top || !node.contains(top)) return 'Control is covered.';
  if (action === 'click') {
    node.click();
    return `Clicked ${ref}`;
  }
  if (typeof text !== 'string' || text.length > 2000) return 'Provide text for fill or select.';
  if (action === 'fill' && (node instanceof HTMLTextAreaElement ||
    (node instanceof HTMLInputElement && /^(text|search|email|url|tel|number)$/.test(node.type))) && !node.readOnly) {
    node.focus();
    node.value = text;
  } else if (action === 'select' && node instanceof HTMLSelectElement) {
    const option = Array.from(node.options).find(o => o.label === text && !o.matches(':disabled'));
    if (!option) return 'Option unavailable.';
    node.selectedIndex = option.index;
  } else return 'Unsupported operation for this control.';
  node.dispatchEvent(new Event('input', { bubbles: true }));
  node.dispatchEvent(new Event('change', { bubbles: true }));
  return `Updated ${ref}`;
}

export async function browserAction(page: WebContents, action: BrowserAction, revision: number): Promise<string> {
  if (action.action === 'reload') {
    page.reload();
    return 'Reload started';
  }
  return page.executeJavaScriptInIsolatedWorld(1004, [{ code: `(${interact})(${JSON.stringify(action)}, ${revision})` }]);
}
