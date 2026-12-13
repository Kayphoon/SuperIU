import { describe, it, expect, afterEach } from 'vitest';
import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as https from 'node:https';
import * as net from 'node:net';
import * as os from 'node:os';
import * as path from 'node:path';
import { once } from 'node:events';
import { WebSocket } from 'ws';
import {
  startServer,
  startPreviewRelay,
  generateSelfSignedCert,
  ensureTlsCredentials,
  resolveTlsActivation,
  createPinnedHttpsAgent,
  matchesTlsFingerprint,
  normalizeTlsFingerprint
} from '../src/server.js';

const tempDirs: string[] = [];

function makeWorkspace(): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-tls-'));
  tempDirs.push(dir);
  return dir;
}

afterEach(() => {
  for (const dir of tempDirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

function httpsRequest(
  url: string,
  options: {
    method?: string;
    headers?: http.OutgoingHttpHeaders;
    body?: string;
    agent: https.Agent;
  }
): Promise<{ status: number; headers: http.IncomingHttpHeaders; body: string }> {
  return new Promise((resolve, reject) => {
    const parsed = new URL(url);
    const req = https.request(
      {
        hostname: parsed.hostname,
        port: Number(parsed.port),
        path: parsed.pathname + parsed.search,
        method: options.method ?? 'GET',
        headers: options.headers,
        agent: options.agent
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (c: Buffer) => chunks.push(c));
        res.on('end', () => {
          resolve({
            status: res.statusCode ?? 0,
            headers: res.headers,
            body: Buffer.concat(chunks).toString('utf-8')
          });
        });
      }
    );
    req.on('error', reject);
    if (options.body) req.write(options.body);
    req.end();
  });
}

function unixGet(socketPath: string, pathname: string): Promise<{ status: number; body: string }> {
  return new Promise((resolve, reject) => {
    const req = http.request({ socketPath, path: pathname, method: 'GET' }, (res) => {
      const chunks: Buffer[] = [];
      res.on('data', (c: Buffer) => chunks.push(c));
      res.on('end', () =>
        resolve({ status: res.statusCode ?? 0, body: Buffer.concat(chunks).toString('utf-8') })
      );
    });
    req.on('error', reject);
    req.end();
  });
}

describe('built-in TLS certificate management', () => {
  it('generates an ECDSA P-256 X.509 v3 cert with IPv4, IPv6 and DNS SANs', () => {
    const mat = generateSelfSignedCert({ hosts: ['203.0.113.10', '2001:db8::1', 'vps.example.test'] });
    const x509 = new crypto.X509Certificate(mat.certPem);
    expect(x509.checkIP('203.0.113.10')).toBe('203.0.113.10');
    expect(x509.checkIP('2001:db8::1')).toBe('2001:db8::1');
    expect(x509.checkHost('vps.example.test')).toBe('vps.example.test');
    expect(mat.fingerprint256).toMatch(/^[0-9a-f]{64}$/);
    expect(matchesTlsFingerprint(mat.certPem, mat.fingerprint256.toUpperCase())).toBe(true);
    expect(normalizeTlsFingerprint(x509.fingerprint256)).toBe(mat.fingerprint256);
  });

  it('persists and reuses self-signed credentials until SAN hosts change', () => {
    const workspace = makeWorkspace();
    const first = ensureTlsCredentials({ workspaceDir: workspace, hosts: ['127.0.0.1', '203.0.113.10'] });
    const second = ensureTlsCredentials({ workspaceDir: workspace, hosts: ['127.0.0.1', '203.0.113.10'] });
    expect(second.fingerprint256).toBe(first.fingerprint256);

    const third = ensureTlsCredentials({ workspaceDir: workspace, hosts: ['127.0.0.1', '203.0.113.99'] });
    expect(third.fingerprint256).not.toBe(first.fingerprint256);
    expect(new crypto.X509Certificate(third.certPem).checkIP('203.0.113.99')).toBe('203.0.113.99');
  });

  it('rejects partial custom cert/key flags', () => {
    const workspace = makeWorkspace();
    expect(() =>
      ensureTlsCredentials({ workspaceDir: workspace, hosts: ['127.0.0.1'], certPath: '/tmp/only-cert.pem' })
    ).toThrow(/Both --tls-cert and --tls-key/);
  });

  it('auto-enables TLS only for non-loopback listeners with matching bare public IP https advertiseUrl', () => {
    expect(
      resolveTlsActivation({
        host: '0.0.0.0',
        port: 7345,
        advertiseUrl: 'https://203.0.113.10:7345'
      })
    ).toEqual({
      enabled: true,
      hosts: expect.arrayContaining(['127.0.0.1', 'localhost', '203.0.113.10'])
    });

    // Reverse proxy domain or mismatched port must stay plain HTTP by default.
    expect(
      resolveTlsActivation({ host: '0.0.0.0', port: 7345, advertiseUrl: 'https://ai.example.com' }).enabled
    ).toBe(false);
    expect(
      resolveTlsActivation({ host: '0.0.0.0', port: 7345, advertiseUrl: 'https://203.0.113.10:443' }).enabled
    ).toBe(false);
    expect(
      resolveTlsActivation({ host: '0.0.0.0', port: 7345, advertiseUrl: 'http://203.0.113.10:7345' }).enabled
    ).toBe(false);
    expect(
      resolveTlsActivation({ host: '127.0.0.1', port: 7345, advertiseUrl: 'https://203.0.113.10:7345' }).enabled
    ).toBe(false);
    expect(
      resolveTlsActivation({
        host: '0.0.0.0',
        port: 7345,
        advertiseUrl: 'https://203.0.113.10:7345',
        explicitTls: false
      }).enabled
    ).toBe(false);
    expect(
      resolveTlsActivation({ host: '127.0.0.1', port: 7345, explicitTls: true }).enabled
    ).toBe(true);
  });
});

async function reserveFreePort(): Promise<number> {
  const srv = net.createServer();
  await new Promise<void>((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const port = (srv.address() as net.AddressInfo).port;
  await new Promise<void>((resolve) => srv.close(() => resolve()));
  return port;
}

describe('dual-listen HTTPS/WSS server with pairing-key gateway auth', () => {
  it('serves plain HTTP on Unix socket, pinned HTTPS+WSS on TCP, and authenticates /ws via pairing key', async () => {
    const workspace = makeWorkspace();
    const socketPath = path.join(workspace, 'server.sock');
    const tcpPort = await reserveFreePort();
    const handle = await startServer({
      workspaceDir: workspace,
      host: '127.0.0.1',
      port: tcpPort,
      socketPath,
      tls: true,
      advertiseUrl: `https://203.0.113.10:${tcpPort}`,
      gatewayToken: 'gw-secret-token',
      webAuth: true,
      quiet: true
    });

    const app = http.createServer((_req, res) => {
      res.writeHead(200, { 'content-type': 'text/plain' });
      res.end('preview-ok');
    });

    let relay: Awaited<ReturnType<typeof startPreviewRelay>> | undefined;
    try {
      expect(handle.tlsEnabled).toBe(true);
      expect(handle.url.startsWith('https://127.0.0.1:')).toBe(true);
      expect(handle.gatewayUrl?.startsWith('wss://127.0.0.1:')).toBe(true);
      expect(handle.tlsFingerprint).toMatch(/^[0-9a-f]{64}$/);
      expect(handle.advertiseUrl).toBe(`https://203.0.113.10:${tcpPort}`);

      // Unix socket remains plain HTTP and exposes advertiseUrl + tlsFingerprint.
      const sockPairing = await unixGet(socketPath, '/api/pairing');
      expect(sockPairing.status).toBe(200);
      expect(JSON.parse(sockPairing.body)).toMatchObject({
        advertiseUrl: `https://203.0.113.10:${tcpPort}`,
        tlsFingerprint: handle.tlsFingerprint
      });
      const sockStatus = await unixGet(socketPath, '/api/status');
      expect(sockStatus.status).toBe(200);
      expect(JSON.parse(sockStatus.body)).toMatchObject({
        advertiseUrl: `https://203.0.113.10:${tcpPort}`,
        tlsFingerprint: handle.tlsFingerprint
      });

      // Pinned HTTPS agent accepts the matching fingerprint and rejects a wrong one.
      const goodAgent = createPinnedHttpsAgent(handle.tlsFingerprint!);
      const badAgent = createPinnedHttpsAgent('0'.repeat(64));

      await expect(
        httpsRequest(`${handle.url}/readyz`, { agent: badAgent })
      ).rejects.toThrow(/TLS pin mismatch/);

      const readyRes = await httpsRequest(`${handle.url}/readyz`, { agent: goodAgent });
      expect(readyRes.status).toBe(200);

      // Pair via HTTPS using a one-time code to get a persistent pairing key.
      const minted = handle.mintConnectCode('https://203.0.113.10:7345', 'Desktop');
      const pairRes = await httpsRequest(`${handle.url}/api/pair`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code: minted.code, label: 'Desktop' }),
        agent: goodAgent
      });
      expect(pairRes.status).toBe(200);
      const setCookie = Array.isArray(pairRes.headers['set-cookie'])
        ? pairRes.headers['set-cookie'][0]
        : pairRes.headers['set-cookie'];
      expect(setCookie).toContain('Secure');
      const pairKey = setCookie!.split(';')[0]!.split('=')[1]!;
      expect(pairKey).toMatch(/^[0-9a-f]{64}$/);

      // WSS /ws accepts the pairing key (in addition to gatewayToken) and rejects bad tokens.
      const registerOverWss = async (token: string): Promise<{ ok: boolean; error?: string }> => {
        const ws = new WebSocket(handle.gatewayUrl!, { agent: goodAgent });
        await once(ws, 'open');
        ws.send(
          JSON.stringify({
            type: 'client.register',
            deviceId: 'mac-test',
            deviceName: 'Mac',
            platform: 'darwin',
            workspaceRoot: workspace,
            token
          })
        );
        const [raw] = await once(ws, 'message');
        ws.close();
        return JSON.parse(raw.toString()) as { ok: boolean; error?: string };
      };

      const pairedAck = await registerOverWss(pairKey);
      expect(pairedAck.ok).toBe(true);

      const wrongAck = await registerOverWss('wrong-token');
      expect(wrongAck.ok).toBe(false);

      // Preview relay works over pinned self-signed HTTPS.
      app.listen(0, '127.0.0.1');
      await once(app, 'listening');
      const appPort = (app.address() as import('node:net').AddressInfo).port;
      relay = await startPreviewRelay(
        new URL(handle.url),
        new URL(`http://localhost:${appPort}/hello`),
        pairKey,
        handle.tlsFingerprint
      );
      const previewRes = await fetch(relay.url, { headers: { 'x-superiu-view': relay.secret } });
      expect(previewRes.status).toBe(200);
      expect(await previewRes.text()).toBe('preview-ok');
    } finally {
      relay?.close();
      app.close();
      await handle.close();
    }
  });
});
