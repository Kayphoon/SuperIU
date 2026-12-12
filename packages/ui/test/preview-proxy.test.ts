import { once } from 'node:events';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { WebSocket, WebSocketServer } from 'ws';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { startPreviewRelay, startServer, type ServerHandle } from '../src/server.js';

describe('paired VPS preview', () => {
  let workspace: string;
  let service: ServerHandle;
  let app: http.Server;
  let relay: Awaited<ReturnType<typeof startPreviewRelay>>;
  let key: string;
  let target: URL;

  beforeEach(async () => {
    workspace = fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-preview-'));
    service = await startServer({ port: 0, workspaceDir: workspace, quiet: true, mcpConfigPath: null });
    const paired = await fetch(`${service.url}/api/pair`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ code: service.mintConnectCode().code })
    });
    key = paired.headers.get('set-cookie')!.split(';')[0].split('=')[1];
    app = http.createServer();
    app.listen(0, '127.0.0.1');
    await once(app, 'listening');
    target = new URL(`http://localhost:${(app.address() as import('node:net').AddressInfo).port}/shop?item=1`);
    relay = await startPreviewRelay(new URL(service.url), target, key);
  });

  afterEach(async () => {
    relay.close();
    await service.close();
    app.close();
    fs.rmSync(workspace, { recursive: true, force: true });
  });

  it('keeps the web app on its own origin and strips pairing and relay credentials', async () => {
    app.on('request', async (req, res) => {
      let body = '';
      for await (const chunk of req) body += chunk;
      res.writeHead(201, { 'set-cookie': 'cart=three; Path=/', 'content-type': 'application/json' });
      res.end(JSON.stringify({ path: req.url, method: req.method, headers: req.headers, body }));
    });
    expect((await fetch(relay.url)).status).toBe(403);
    const response = await fetch(relay.url, {
      method: 'POST', headers: { 'x-superiu-view': relay.secret, cookie: 'cart=two' }, body: '三'
    });
    expect(response.status).toBe(201);
    expect(response.headers.get('set-cookie')).toBe('cart=three; Path=/');
    const seen = await response.json();
    expect(seen).toMatchObject({ method: 'POST', path: '/shop?item=1', headers: { cookie: 'cart=two' }, body: '三' });
    expect(JSON.stringify(seen)).not.toContain(key);
    expect(JSON.stringify(seen)).not.toContain(relay.secret);
  });

  it('requires the pairing key even from loopback and refuses privileged ports and the console', async () => {
    const request = (port: number, token: string) => fetch(`${service.url}/api/preview`, {
      method: 'POST', headers: {
        authorization: `Bearer ${token}`,
        'x-superiu-preview': Buffer.from(JSON.stringify({ port, method: 'GET', path: '/', headers: {} })).toString('base64url')
      }
    });
    expect((await request(Number(target.port), 'a'.repeat(64))).status).toBe(403);
    expect((await request(Number(new URL(service.url).port), key)).status).toBe(403);
    expect((await request(1023, key)).status).toBe(403);
  });

  it('carries hot updates and shuts down upgraded sockets when the preview closes', async () => {
    const ws = new WebSocketServer({ server: app });
    ws.on('connection', (client, req) => client.send(`${req.url} ${client.protocol} ${!!req.headers.authorization}`));
    const client = new WebSocket(relay.url.href.replace('http:', 'ws:'), 'vite-hmr', { headers: { 'x-superiu-view': relay.secret } });
    const [message] = await once(client, 'message');
    expect(message.toString()).toBe('/shop?item=1 vite-hmr false');
    const closed = once(client, 'close');
    relay.close();
    await closed;
    ws.close();
  });
});
