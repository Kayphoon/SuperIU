import { describe, expect, it } from 'vitest';
import { previewElement } from '../src/preview_element.js';

const url = 'http://localhost:5173/cart?token=secret#payment';
const button = { tag: 'button', selector: 'button.checkout', label: '  Pay\n now ' };

describe('preview element references', () => {
  it('takes the route from the preview and only includes bounded location hints', () => {
    const raw = { ...button, source: 'C:\\user\\app\\src\\ui\\Cart.tsx:27:4', path: '/forged', value: 'secret' };
    expect(previewElement(raw, url)).toEqual({ ...button, label: 'Pay now', path: '/cart', source: 'src/ui/Cart.tsx:27' });
    expect(previewElement({ ...button, label: 'a'.repeat(200) }, url)?.label).toHaveLength(100);
  });

  it.each([undefined, '../../Cart.vue:42', '/etc/passwd', 'src/Cart.tsx:0'])('falls back to the DOM for %s', source => {
    expect(previewElement({ ...button, source }, url)).toEqual({ ...button, label: 'Pay now', path: '/cart' });
  });

  it.each([null, {}, { ...button, tag: '<img>' }, { ...button, selector: 42 }])('rejects malformed picks', raw => {
    expect(previewElement(raw, url)).toBeNull();
  });
});
