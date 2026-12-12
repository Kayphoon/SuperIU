/** The console trusts loopback callers. Exclude its port even through a localhost alias. */
export function previewUrl(input: string, consoleUrl: string): URL | null {
  if (typeof input !== 'string') return null;
  const raw = input.trim();
  const url = URL.parse(/^https?:\/\//i.test(raw) ? raw : `http://${raw}`);
  if (!url || !['localhost', '127.0.0.1', '[::1]'].includes(url.hostname)) return null;
  if (url.username || url.password || !Number(url.port) || url.port === URL.parse(consoleUrl)?.port) return null;
  return url;
}

export function allowsPreviewRequest(target: URL, raw: string): boolean {
  const url = URL.parse(raw);
  if (!url || url.username || url.password || url.host !== target.host) return false;
  return url.protocol === target.protocol || url.protocol === (target.protocol === 'https:' ? 'wss:' : 'ws:');
}
