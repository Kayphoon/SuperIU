import * as http from 'node:http';
import * as https from 'node:https';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import type { Duplex } from 'node:stream';
import type { AuthLayer } from './auth/middleware.js';
import { createPinnedHttpsAgent } from './tls.js';

const endpoint = '/api/preview';
const metadata = 'x-superiu-preview';
const encode = (data: unknown) => Buffer.from(JSON.stringify(data)).toString('base64url');
const decode = (value: string) => JSON.parse(Buffer.from(value, 'base64url').toString());

// The outer request belongs to the paired desktop. Only the inner headers belong to the app.
function appHeaders(raw: http.IncomingHttpHeaders): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const [name, value] of Object.entries(raw)) {
    if (/^(accept(-language|-encoding)?|content-type|cookie|range|if-none-match|if-modified-since|user-agent|x-requested-with|x-csrf-token)$/.test(name)
      && typeof value === 'string') headers[name] = value;
  }
  return headers;
}

function responseHeaders(raw: http.IncomingHttpHeaders): http.OutgoingHttpHeaders {
  const headers: http.OutgoingHttpHeaders = {};
  for (const [name, value] of Object.entries(raw)) {
    if (!/^(connection|keep-alive|upgrade|transfer-encoding|trailer|proxy-.*|alt-svc|x-superiu-.*)$/i.test(name)) headers[name] = value;
  }
  return headers;
}

// Both hops carry the original WebSocket handshake, including Vite's subprotocol.
function forwardUpgrade(req: http.IncomingMessage, socket: Duplex, head: Buffer, url: URL,
  headers: http.OutgoingHttpHeaders, sockets: Set<Duplex>, agent?: https.Agent): void {
  if (req.headers.upgrade?.toLowerCase() !== 'websocket') return void socket.destroy();
  for (const [name, value] of Object.entries(req.headers)) {
    if (name.startsWith('sec-websocket-')) headers[name] = value;
  }
  headers.connection = 'Upgrade';
  headers.upgrade = 'websocket';
  const transport = url.protocol === 'https:' ? https : http;
  const upstream = transport.request(url, { headers, agent: url.protocol === 'https:' && agent ? agent : false });
  sockets.add(socket);
  const timer = setTimeout(() => upstream.destroy(), 10_000);
  socket.once('close', () => {
    clearTimeout(timer);
    sockets.delete(socket);
    upstream.destroy();
  });
  socket.on('error', () => socket.destroy());
  upstream.on('error', () => socket.destroy());
  upstream.once('response', response => { response.resume(); socket.destroy(); });
  upstream.once('upgrade', (response, peer, extra) => {
    clearTimeout(timer);
    if (socket.destroyed) return void peer.destroy();
    peer.on('error', () => peer.destroy());
    peer.once('close', () => socket.destroy());
    socket.once('close', () => peer.destroy());
    socket.write('HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n');
    for (const [name, value] of Object.entries(response.headers)) {
      if (name.startsWith('sec-websocket-')) socket.write(`${name}: ${value}\r\n`);
    }
    socket.write('\r\n');
    if (head.length) peer.write(head);
    if (extra.length) socket.write(extra);
    socket.pipe(peer).pipe(socket);
  });
  upstream.end();
}

/** Server side. Never serve development HTML, redirects or cookies on the console origin. */
export class PreviewProxy {
  private readonly sockets = new Set<Duplex>();
  private readonly auth: AuthLayer;
  private readonly consolePort: number;

  constructor(auth: AuthLayer, consolePort: number) {
    this.auth = auth;
    this.consolePort = consolePort;
  }

  private target(req: http.IncomingMessage) {
    // A reverse proxy may itself be a trusted loopback peer. Still require a real pairing key.
    const key = req.headers.authorization?.match(/^Bearer ([a-f0-9]{64})$/)?.[1];
    const value = req.headers[metadata];
    if (!key || req.headers.origin || typeof value !== 'string' || !this.auth.store.verify(key)) return;
    try {
      const { port, ipv6, path, method, headers, origin } = decode(value);
      if (!Number.isInteger(port) || port < 1024 || port > 65535 || port === this.consolePort) return;
      if (typeof path !== 'string' || !path.startsWith('/') || typeof method !== 'string'
        || !/^(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS)$/.test(method)) return;
      const url = new URL(`http://${ipv6 ? '[::1]' : '127.0.0.1'}:${port}${path}`);
      const outbound = appHeaders(headers);
      if (origin) outbound.origin = url.origin;
      for (const [name, item] of Object.entries(outbound)) http.validateHeaderValue(name, item);
      return { url, method, headers: outbound };
    } catch { return; }
  }

  handle(req: http.IncomingMessage, res: http.ServerResponse): boolean {
    if (req.url !== endpoint) return false;
    const target = req.method === 'POST' && this.target(req);
    if (!target) { res.writeHead(403).end(); return true; }
    const upstream = http.request(target.url, { method: target.method, headers: target.headers, agent: false }, response => {
      const headers = responseHeaders(response.headers);
      res.writeHead(200, {
        'content-type': 'application/octet-stream', 'x-content-type-options': 'nosniff', 'cache-control': 'no-store',
        [metadata]: encode({ status: response.statusCode, headers })
      });
      response.on('error', () => res.destroy());
      response.pipe(res);
    });
    upstream.setTimeout(30_000, () => upstream.destroy());
    upstream.on('error', () => res.headersSent ? res.destroy() : res.writeHead(502).end());
    res.on('close', () => upstream.destroy());
    req.pipe(upstream);
    return true;
  }

  attach(server: http.Server | https.Server): void {
    server.on('upgrade', (req, socket, head) => {
      if (req.url !== endpoint) return;
      const target = this.target(req);
      if (!target) return socket.destroy();
      forwardUpgrade(req, socket, head, target.url, target.headers, this.sockets);
    });
  }

  close(): void {
    for (const socket of this.sockets) socket.destroy();
  }
}

/** Desktop side. The temporary listener only accepts requests from this preview partition. */
export async function startPreviewRelay(service: URL, target: URL, key: string, tlsFingerprint?: string) {
  const remote = new URL(endpoint, service);
  const transport = remote.protocol === 'https:' ? https : http;
  const pinnedAgent = remote.protocol === 'https:' && tlsFingerprint ? createPinnedHttpsAgent(tlsFingerprint) : undefined;
  const secret = randomUUID();
  const sockets = new Set<Duplex>();
  function envelope(req: http.IncomingMessage) {
    if (req.headers['x-superiu-view'] !== secret || req.headers.host !== url.host) return;
    return {
      authorization: `Bearer ${key}`,
      [metadata]: encode({ port: Number(target.port), ipv6: target.hostname === '[::1]', path: req.url,
        method: req.method, headers: appHeaders(req.headers), origin: !!req.headers.origin })
    };
  }
  const server = http.createServer((req, res) => {
    const headers = envelope(req);
    if (!headers) return res.writeHead(403).end();
    const upstream = transport.request(remote, { method: 'POST', headers, ...(pinnedAgent ? { agent: pinnedAgent } : {}) }, response => {
      try {
        const info = response.headers[metadata];
        if (response.statusCode !== 200 || typeof info !== 'string') throw new Error('No preview');
        const { status, headers: raw } = decode(info);
        const app = responseHeaders(raw);
        if (typeof app.location === 'string') {
          const location = new URL(app.location, new URL(url.origin + req.url));
          if (location.origin === target.origin || location.origin === `http://127.0.0.1:${target.port}`) {
            location.host = url.host;
            app.location = location.href;
          }
        }
        res.writeHead(status, app);
        response.on('error', () => res.destroy());
        response.pipe(res);
      } catch {
        response.destroy();
        res.destroy();
      }
    });
    upstream.setTimeout(35_000, () => upstream.destroy());
    upstream.on('error', () => res.destroy());
    res.on('close', () => upstream.destroy());
    req.pipe(upstream);
  });
  server.on('upgrade', (req, socket, head) => {
    const headers = envelope(req);
    if (!headers) return socket.destroy();
    forwardUpgrade(req, socket, head, remote, headers, sockets, pinnedAgent);
  });
  const url = new URL(target);
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  url.host = `127.0.0.1:${(server.address() as import('node:net').AddressInfo).port}`;
  return {
    url,
    secret,
    close() {
      server.close();
      server.closeAllConnections();
      for (const socket of sockets) socket.destroy();
    }
  };
}
