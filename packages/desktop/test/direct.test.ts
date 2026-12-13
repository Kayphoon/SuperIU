import { describe, expect, it, vi, afterEach } from 'vitest';
import * as https from 'node:https';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { WebSocketServer } from 'ws';
import { generateSelfSignedCert } from '@agent/ui';
import {
  connectDirect,
  directGatewayUrl,
  directService,
  discoverAndPairDirectUpgrade,
  isUpgradeablePublicUrl
} from '../src/direct.js';
import { GatewayClient } from '../src/gateway_client.js';
import { PinnedCertRegistry } from '../src/tls_pin.js';

const url = 'https://chat.example.org:7443';
const code = 'abcdEFG_12345678-abcdefghijklmno';
const link = `${url}/auth/connect/${code}?label=Desktop#fragment`;

describe('direct desktop connections', () => {
  it('accepts a pairing link in either field without navigating to it', () => {
    expect(directService({ url: link })).toEqual({ url, token: code });
    expect(directService({ url: url + '/?from=web', token: link })).toEqual({ url, token: code });
  });

  it.each([
    { url: 'file:///tmp/index.html' },
    { url: 'https://user:pass@chat.example.org' },
    { url: 'http://chat.example.org', token: code },
    { url: 'https://chat.example.org', token: link },
    { url, token: `${url}/auth/connect/` }
  ])('rejects an unsafe or mismatched input %#', input => {
    expect(() => directService(input)).toThrow();
  });

  it.each([
    [code, { code }],
    ['AB'.repeat(32), { key: 'ab'.repeat(32) }]
  ] as const)('pairs before checking access to the conversation %#', async (token, credential) => {
    const request = vi.fn()
      .mockResolvedValueOnce(Response.json({ ok: true }))
      .mockResolvedValueOnce(Response.json({ sessionId: 'main' }));
    await connectDirect({ url, token }, request);
    expect(request).toHaveBeenNthCalledWith(1, `${url}/api/pair`, expect.objectContaining({
      method: 'POST', redirect: 'error', credentials: 'include',
      body: JSON.stringify({ ...credential, label: 'SuperIU Desktop' })
    }));
    expect(request).toHaveBeenNthCalledWith(2, `${url}/api/status`, expect.objectContaining({
      credentials: 'include', cache: 'no-store', redirect: 'error'
    }));
  });

  it('rejects a revoked session without replaying a pairing request', async () => {
    const request = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
    await expect(connectDirect({ url }, request)).rejects.toThrow('重新配对');
    expect(request).toHaveBeenCalledExactlyOnceWith(`${url}/api/status`, expect.anything());
  });

  it('does not accept public health information as a usable session', async () => {
    await expect(connectDirect({ url }, async () => Response.json({ ok: true }))).rejects.toThrow('会话');
  });

  it('derives same-origin gateway WebSocket URLs and filters upgradeable public HTTPS URLs', () => {
    expect(directGatewayUrl('https://203.0.113.10:7345/chat')).toBe('wss://203.0.113.10:7345/ws');
    expect(directGatewayUrl('http://127.0.0.1:3000')).toBe('ws://127.0.0.1:3000/ws');

    expect(isUpgradeablePublicUrl('https://203.0.113.10:7345/foo')).toBe('https://203.0.113.10:7345');
    expect(isUpgradeablePublicUrl('https://ai.example.com')).toBe('https://ai.example.com');
    expect(isUpgradeablePublicUrl('http://203.0.113.10:7345')).toBeNull();
    expect(isUpgradeablePublicUrl('https://127.0.0.1:7345')).toBeNull();
    expect(isUpgradeablePublicUrl('https://localhost:7345')).toBeNull();
    expect(isUpgradeablePublicUrl('https://[::1]:7345')).toBeNull();
    expect(isUpgradeablePublicUrl('https://user:pass@203.0.113.10:7345')).toBeNull();
  });
});

describe('PinnedCertRegistry', () => {
  it('returns 0 on exact SHA-256 match, -2 on mismatch, and -3 when unpinned', () => {
    const certA = generateSelfSignedCert({ hosts: ['203.0.113.10'] });
    const certB = generateSelfSignedCert({ hosts: ['203.0.113.10'] });
    const registry = new PinnedCertRegistry();

    expect(registry.verify('203.0.113.10', certA.certPem)).toBe(-3);

    const colonFp = certA.fingerprint256.match(/../g)!.join(':').toUpperCase();
    expect(registry.pin('https://203.0.113.10:7345', colonFp)).toBe(true);
    expect(registry.verify('203.0.113.10', certA.certPem)).toBe(0);
    expect(registry.verify('203.0.113.10', certB.certPem)).toBe(-2);
    expect(registry.verify('other.example.com', certB.certPem)).toBe(-3);

    registry.unpin('https://203.0.113.10:7345');
    expect(registry.verify('203.0.113.10', certA.certPem)).toBe(-3);
  });
});

describe('discoverAndPairDirectUpgrade', () => {
  const fp = 'a1'.repeat(32);

  it('reuses an already-paired public HTTPS session without minting a new code', async () => {
    const pinned: Array<[string, string]> = [];
    const tunnelRequest = vi.fn().mockResolvedValueOnce(
      Response.json({ advertiseUrl: 'https://203.0.113.10:7345', tlsFingerprint: fp })
    );
    const publicRequest = vi.fn().mockResolvedValueOnce(
      Response.json({ sessionId: 'main' })
    );

    const res = await discoverAndPairDirectUpgrade({
      tunnelBaseUrl: 'http://127.0.0.1:54321',
      onPinCert: (origin, pin) => pinned.push([origin, pin]),
      tunnelRequest,
      publicRequest
    });

    expect(res).toEqual({
      url: 'https://203.0.113.10:7345',
      tlsFingerprint: fp,
      pairedNow: false
    });
    expect(pinned).toEqual([['https://203.0.113.10:7345', fp]]);
    expect(tunnelRequest).toHaveBeenCalledTimes(1);
    expect(publicRequest).toHaveBeenCalledTimes(1);
  });

  it('mints a one-time code over the SSH tunnel and silently pairs when public /api/status returns 401', async () => {
    const flushCookies = vi.fn().mockResolvedValue(undefined);
    const tunnelRequest = vi.fn()
      .mockResolvedValueOnce(Response.json({ advertiseUrl: 'https://203.0.113.10:7345', tlsFingerprint: fp }))
      .mockResolvedValueOnce(Response.json({ code: 'one_time_code_1234567890123456' }));
    const publicRequest = vi.fn()
      .mockResolvedValueOnce(new Response(null, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ ok: true }))
      .mockResolvedValueOnce(Response.json({ sessionId: 'main' }));

    const res = await discoverAndPairDirectUpgrade({
      tunnelBaseUrl: 'http://127.0.0.1:54321',
      tunnelRequest,
      publicRequest,
      flushCookies
    });

    expect(res).toEqual({
      url: 'https://203.0.113.10:7345',
      tlsFingerprint: fp,
      pairedNow: true
    });
    expect(tunnelRequest).toHaveBeenNthCalledWith(
      2,
      'http://127.0.0.1:54321/api/pairing/code',
      expect.objectContaining({ method: 'POST' })
    );
    expect(publicRequest).toHaveBeenNthCalledWith(
      2,
      'https://203.0.113.10:7345/api/pair',
      expect.objectContaining({ method: 'POST', credentials: 'include' })
    );
    expect(flushCookies).toHaveBeenCalledTimes(1);
  });

  it('unpins and returns null when the public HTTPS endpoint is unreachable or non-HTTPS', async () => {
    const unpinned: string[] = [];
    const unreachable = await discoverAndPairDirectUpgrade({
      tunnelBaseUrl: 'http://127.0.0.1:54321',
      onUnpinCert: (origin) => unpinned.push(origin),
      tunnelRequest: async () => Response.json({ advertiseUrl: 'https://203.0.113.10:7345', tlsFingerprint: fp }),
      publicRequest: async () => {
        throw new Error('ECONNREFUSED');
      }
    });
    expect(unreachable).toBeNull();
    expect(unpinned).toEqual(['https://203.0.113.10:7345']);

    const plainHttp = await discoverAndPairDirectUpgrade({
      tunnelBaseUrl: 'http://127.0.0.1:54321',
      tunnelRequest: async () => Response.json({ advertiseUrl: 'http://203.0.113.10:7345' }),
      publicRequest: vi.fn()
    });
    expect(plainHttp).toBeNull();
  });
});

describe('GatewayClient over pinned wss://', () => {
  const cleanups: Array<() => Promise<void> | void> = [];

  afterEach(async () => {
    for (const fn of cleanups.splice(0)) await fn();
  });

  it('connects when tlsFingerprint matches the self-signed leaf cert and rejects mismatches', async () => {
    const certA = generateSelfSignedCert({ hosts: ['127.0.0.1'] });
    const certB = generateSelfSignedCert({ hosts: ['127.0.0.1'] });
    const httpsServer = https.createServer({ cert: certA.certPem, key: certA.keyPem });
    const wss = new WebSocketServer({ server: httpsServer, path: '/ws' });
    wss.on('connection', (ws) => {
      ws.on('message', (raw) => {
        const msg = JSON.parse(raw.toString()) as { type: string; token?: string };
        if (msg.type === 'client.register') {
          ws.send(
            JSON.stringify({
              type: 'server.register.ack',
              ok: msg.token === 'pair-key-1',
              sessionId: 'sess-1',
              serverVersion: '0.2.81',
              protocolVersion: 1
            })
          );
        }
      });
    });
    await new Promise<void>((resolve) => httpsServer.listen(0, '127.0.0.1', resolve));
    const port = (httpsServer.address() as import('node:net').AddressInfo).port;
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-wss-pin-'));
    cleanups.push(() => {
      wss.close();
      httpsServer.close();
      fs.rmSync(workspace, { recursive: true, force: true });
    });

    const good = new GatewayClient({
      url: `wss://127.0.0.1:${port}/ws`,
      token: 'pair-key-1',
      workspaceRoot: workspace,
      deviceId: 'dev-1',
      tlsFingerprint: certA.fingerprint256
    });
    cleanups.push(() => good.close());
    good.connect();

    await vi.waitFor(() => {
      expect(good.connectionState).toBe('connected');
    }, { timeout: 3_000 });

    const bad = new GatewayClient({
      url: `wss://127.0.0.1:${port}/ws`,
      token: 'pair-key-1',
      workspaceRoot: workspace,
      deviceId: 'dev-2',
      tlsFingerprint: certB.fingerprint256
    });
    cleanups.push(() => bad.close());
    bad.connect();
    await new Promise((r) => setTimeout(r, 300));
    expect(bad.connectionState).not.toBe('connected');
  });
});
