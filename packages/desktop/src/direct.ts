import type { CustomUrlConfig } from './settings.js';
import { normalizeTlsFingerprint } from './tls_pin.js';

/** Strip one-time codes before an address reaches settings, logs or navigation. */
export function directService({ url, token, tlsFingerprint }: CustomUrlConfig): CustomUrlConfig {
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
  const pin = normalizeTlsFingerprint(tlsFingerprint);
  return {
    url: target.origin + (target.pathname === '/' ? '' : target.pathname),
    token: credential,
    ...(pin ? { tlsFingerprint: pin } : {})
  };
}

/** Derive the同源 WebSocket gateway endpoint (`/ws`) for a direct HTTP/HTTPS service URL. */
export function directGatewayUrl(serviceUrl: string): string {
  const parsed = new URL(serviceUrl);
  const wsProto = parsed.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${wsProto}//${parsed.host}/ws`;
}

function isLoopbackHost(hostname: string): boolean {
  const clean = hostname.trim().toLowerCase().replace(/^\[|\]$/g, '');
  if (clean === 'localhost' || clean === '::1') return true;
  if (clean.startsWith('::ffff:127.')) return true;
  return /^127\./.test(clean);
}

/**
 * Return the canonical `https://...` origin when `rawUrl` is an eligible public
 * HTTPS endpoint for SSH → HTTPS/WSS upgrade, or `null` otherwise.
 */
export function isUpgradeablePublicUrl(rawUrl: string | undefined): string | null {
  if (!rawUrl || typeof rawUrl !== 'string') return null;
  const parsed = URL.parse(rawUrl.trim());
  if (!parsed || parsed.protocol !== 'https:' || parsed.username || parsed.password) {
    return null;
  }
  if (!parsed.hostname || isLoopbackHost(parsed.hostname)) {
    return null;
  }
  return parsed.origin;
}

/** Use the same cookie jar as the console. Only the server issues a persistent HttpOnly key. */
export async function connectDirect(
  service: CustomUrlConfig,
  request: (url: string, init: RequestInit) => Promise<Response>,
  timeoutMs = 10_000
): Promise<void> {
  const { origin } = new URL(service.url);
  const options = {
    credentials: 'include', redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(timeoutMs)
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

export interface DirectUpgradeDiscoveryOptions {
  /** Local SSH tunnel base URL, e.g. `http://127.0.0.1:54321`. */
  tunnelBaseUrl: string;
  /** Optional fallback `advertiseUrl` from local remote settings when server reports none. */
  fallbackAdvertiseUrl?: string;
  /** Register a pinned leaf certificate SHA-256 before probing `directUrl`. */
  onPinCert?: (origin: string, fingerprint: string) => void;
  /** Remove a temporary pin if probing/pairing fails. */
  onUnpinCert?: (origin: string) => void;
  /** Plain loopback fetch against the local SSH tunnel. */
  tunnelRequest: (url: string, init?: RequestInit) => Promise<Response>;
  /** Session-cookie-aware fetch against the public HTTPS endpoint. */
  publicRequest: (url: string, init?: RequestInit) => Promise<Response>;
  /** Flush persisted cookies after exchanging a pairing code. */
  flushCookies?: () => Promise<void>;
  /** Per-request timeout in ms (defaults to 5000). */
  timeoutMs?: number;
}

export interface DirectUpgradeResult {
  url: string;
  tlsFingerprint?: string;
  pairedNow: boolean;
}

/**
 * Over an established SSH tunnel, discover whether the remote server advertises
 * a reachable public HTTPS/WSS endpoint, silently pair if needed, and return
 * the direct connection target to persist for subsequent launches.
 */
export async function discoverAndPairDirectUpgrade(
  options: DirectUpgradeDiscoveryOptions
): Promise<DirectUpgradeResult | null> {
  const timeoutMs = options.timeoutMs ?? 5_000;
  const tunnelOrigin = options.tunnelBaseUrl.replace(/\/+$/, '');

  let advertised: string | undefined;
  let tlsFingerprint: string | undefined;

  try {
    const pairingRes = await options.tunnelRequest(`${tunnelOrigin}/api/pairing`, {
      method: 'GET',
      cache: 'no-store',
      signal: AbortSignal.timeout(timeoutMs)
    });
    if (pairingRes.ok) {
      const data = (await pairingRes.json()) as { advertiseUrl?: unknown; tlsFingerprint?: unknown };
      if (typeof data.advertiseUrl === 'string' && data.advertiseUrl.trim()) {
        advertised = data.advertiseUrl.trim();
      }
      if (typeof data.tlsFingerprint === 'string') {
        tlsFingerprint = normalizeTlsFingerprint(data.tlsFingerprint);
      }
    }
  } catch {
    // Fall back to /api/status below.
  }

  if (!advertised || !tlsFingerprint) {
    try {
      const statusRes = await options.tunnelRequest(`${tunnelOrigin}/api/status`, {
        method: 'GET',
        cache: 'no-store',
        signal: AbortSignal.timeout(timeoutMs)
      });
      if (statusRes.ok) {
        const data = (await statusRes.json()) as { advertiseUrl?: unknown; tlsFingerprint?: unknown };
        if (!advertised && typeof data.advertiseUrl === 'string' && data.advertiseUrl.trim()) {
          advertised = data.advertiseUrl.trim();
        }
        if (!tlsFingerprint && typeof data.tlsFingerprint === 'string') {
          tlsFingerprint = normalizeTlsFingerprint(data.tlsFingerprint);
        }
      }
    } catch {
      // Nothing else to query over tunnel.
    }
  }

  const origin = isUpgradeablePublicUrl(advertised || options.fallbackAdvertiseUrl);
  if (!origin) return null;

  if (tlsFingerprint) {
    options.onPinCert?.(origin, tlsFingerprint);
  }

  const publicOpts = {
    credentials: 'include',
    redirect: 'error',
    cache: 'no-store',
    signal: AbortSignal.timeout(timeoutMs)
  } as const;

  try {
    const probe = await options.publicRequest(`${origin}/api/status`, publicOpts);
    if (probe.ok) {
      const body = (await probe.json()) as { sessionId?: unknown };
      if (typeof body.sessionId === 'string') {
        return { url: origin, ...(tlsFingerprint ? { tlsFingerprint } : {}), pairedNow: false };
      }
      if (tlsFingerprint) options.onUnpinCert?.(origin);
      return null;
    }

    if (probe.status !== 401 && probe.status !== 403) {
      if (tlsFingerprint) options.onUnpinCert?.(origin);
      return null;
    }

    // Reachable over HTTPS, just needs a pairing cookie for this desktop session.
    const mintRes = await options.tunnelRequest(`${tunnelOrigin}/api/pairing/code`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ label: 'SuperIU Desktop' }),
      cache: 'no-store',
      signal: AbortSignal.timeout(timeoutMs)
    });
    if (!mintRes.ok) {
      if (tlsFingerprint) options.onUnpinCert?.(origin);
      return null;
    }
    const minted = (await mintRes.json()) as { code?: unknown };
    if (typeof minted.code !== 'string' || !minted.code) {
      if (tlsFingerprint) options.onUnpinCert?.(origin);
      return null;
    }

    await connectDirect(
      { url: origin, token: minted.code, ...(tlsFingerprint ? { tlsFingerprint } : {}) },
      (u, init) => options.publicRequest(u, init),
      timeoutMs
    );
    await options.flushCookies?.();
    return { url: origin, ...(tlsFingerprint ? { tlsFingerprint } : {}), pairedNow: true };
  } catch {
    if (tlsFingerprint) options.onUnpinCert?.(origin);
    return null;
  }
}
