import type { PreviewElement } from './ipc.js';

// Page metadata is a search hint, never a path to open. Drop absolute prefixes and URL secrets.
export function previewElement(raw: unknown, url: string): PreviewElement | null {
  if (!raw || typeof raw !== 'object') return null;
  const { tag, label, selector, source } = raw as Partial<PreviewElement>;
  if (typeof tag !== 'string' || !/^[a-z][\w-]{0,48}$/i.test(tag)) return null;
  if (typeof selector !== 'string' || !selector) return null;
  const clean = (text: string, limit: number) => text.replace(/\s+/g, ' ').trim().slice(0, limit);
  const element: PreviewElement = {
    tag,
    label: typeof label === 'string' ? clean(label, 100) : '',
    selector: clean(selector, 256),
    path: new URL(url).pathname.slice(0, 160)
  };
  if (typeof source === 'string') {
    const file = source.replaceAll('\\', '/').split(/[?#]/)[0];
    const match = file.match(/(?:^|\/)((?:src\/(?:[\w.-]+\/)*)?[\w.-]+\.(?:[jt]sx?|vue|svelte|html):[1-9]\d{0,6})(?::\d+)?$/i);
    if (match && !file.split('/').includes('..')) element.source = match[1];
  }
  return element;
}
