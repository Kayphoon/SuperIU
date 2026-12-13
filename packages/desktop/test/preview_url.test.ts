import { describe, expect, it } from 'vitest';
import { allowsPreviewRequest, previewUrl } from '../src/preview_url.js';

const consoleUrl = 'http://127.0.0.1:4000/';

describe('local preview isolation', () => {
  it('accepts loopback dev servers and preserves routes', () => {
    expect(previewUrl(' localhost:5173/shop?a=1#cart ', consoleUrl)?.href)
      .toBe('http://localhost:5173/shop?a=1#cart');
    expect(previewUrl('https://[::1]:8443', consoleUrl)?.host).toBe('[::1]:8443');
  });

  it.each([
    'file:///etc/hosts', 'javascript:alert(1)', 'localhost', 'localhost:0', 'localhost:65536',
    'http://localhost.example.com:3000', 'http://localhost:5173@example.com:8080',
    'http://user:secret@127.0.0.1:3000', '127.0.0.1:4000/api/status', 'localhost:4000', '[::1]:4000'
  ])('rejects %s', (url) => {
    expect(previewUrl(url, consoleUrl)).toBeNull();
  });

  it('keeps the local engine private after switching to a direct connection', () => {
    const direct = 'https://console.example.com';
    expect(previewUrl('localhost:4000/api/status', direct, 4000)).toBeNull();
    expect(previewUrl('127.0.0.1:5173', direct, 4000)?.port).toBe('5173');
  });

  it('limits resources and hot updates to the selected server', () => {
    const app = new URL('http://127.0.0.1:5173');
    expect(allowsPreviewRequest(app, 'http://127.0.0.1:5173/src/index.js')).toBe(true);
    expect(allowsPreviewRequest(app, 'ws://127.0.0.1:5173/?token=dev')).toBe(true);
    expect(allowsPreviewRequest(app, 'ws://127.0.0.1:4000/ws')).toBe(false);
    expect(allowsPreviewRequest(app, consoleUrl)).toBe(false);
    expect(allowsPreviewRequest(app, 'http://example.com:5173/')).toBe(false);
    expect(allowsPreviewRequest(app, 'file:///index.html')).toBe(false);
    const secure = new URL('https://localhost:8443');
    expect(allowsPreviewRequest(secure, 'wss://localhost:8443/')).toBe(true);
    expect(allowsPreviewRequest(secure, 'ws://localhost:8443/')).toBe(false);
  });
});
