import type { CustomUrlConfig } from './settings.js';

/** Strip one-time codes before an address reaches settings, logs or navigation. */
export function directService({ url, token }: CustomUrlConfig): CustomUrlConfig {
  const target = URL.parse(url);
  if (!target || !['https:', 'http:'].includes(target.protocol) || target.username || target.password) {
    throw new Error('请输入有效的 SuperIU 服务地址。');
  }
  let credential = token?.trim();
  if (credential && /^https?:\/\//i.test(credential)) {
    const link = URL.parse(credential);
    if (!link || link.origin !== target.origin || link.username || link.password) {
      throw new Error('配对链接与服务地址不匹配，请检查后重试。');
    }
    credential = link.pathname.match(/^\/auth\/connect\/([\w-]+)$/)?.[1];
    if (!credential) throw new Error('请输入有效的配对链接。');
  }
  if (target.pathname.startsWith('/auth/connect/')) {
    credential = target.pathname.match(/^\/auth\/connect\/([\w-]+)$/)?.[1];
    if (!credential) throw new Error('请输入有效的配对链接。');
    target.pathname = '/';
  }
  if (credential && target.protocol !== 'https:' && !['localhost', '127.0.0.1', '[::1]'].includes(target.hostname)) {
    throw new Error('远程配对需要 HTTPS，请检查服务地址。');
  }
  return { url: target.origin + (target.pathname === '/' ? '' : target.pathname), token: credential };
}

/** Use the same cookie jar as the console. Only the server issues a persistent HttpOnly key. */
export async function connectDirect(
  service: CustomUrlConfig,
  request: (url: string, init: RequestInit) => Promise<Response>
): Promise<void> {
  const { origin } = new URL(service.url);
  const options = {
    credentials: 'include', redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(10_000)
  } as const;
  const token = service.token;
  if (token) {
    const credential = /^[a-f\d]{64}$/i.test(token) ? { key: token.toLowerCase() } : { code: token };
    const paired = await request(`${origin}/api/pair`, {
      ...options, method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...credential, label: 'SuperIU Desktop' })
    });
    if (paired.status === 429) throw new Error('配对尝试过于频繁，请稍后重试。');
    if (!paired.ok || !(await paired.json() as { ok?: boolean }).ok) {
      throw new Error('配对失败，请使用新的配对链接或有效密钥。');
    }
  }
  // Static assets and /readyz are public even when the conversation requires pairing.
  const status = await request(`${origin}/api/status`, options);
  if (status.status === 401 || status.status === 403) {
    throw new Error('需要重新配对。请在服务端运行 superiu-server pair，粘贴新链接后重试。');
  }
  if (!status.ok || typeof (await status.json() as { sessionId?: string }).sessionId !== 'string') {
    throw new Error('无法读取会话，请检查服务地址和运行状态。');
  }
}
