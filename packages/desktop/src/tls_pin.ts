/**
 * TLS certificate fingerprint pinning for bare-IP HTTPS/WSS direct connections.
 *
 * Kept Electron-free so `GatewayClient`, direct-probe helpers and unit tests can
 * verify real TLS handshakes without an Electron runtime.
 */

import * as crypto from 'node:crypto';
import * as https from 'node:https';
import * as net from 'node:net';
import type { Duplex } from 'node:stream';
import * as tls from 'node:tls';

/** Normalize a SHA-256 fingerprint (`AA:BB:...` or `aabb...`) to 64 lowercase hex chars. */
export function normalizeTlsFingerprint(raw: string | undefined): string | undefined {
  if (typeof raw !== 'string') return undefined;
  const cleaned = raw.replace(/[:\s-]/g, '').toLowerCase();
  return /^[0-9a-f]{64}$/.test(cleaned) ? cleaned : undefined;
}

/** Constant-time verification of a PEM or DER certificate against a 64-hex SHA-256 pin. */
export function matchesPinnedCert(cert: string | Buffer, expectedFingerprint: string): boolean {
  const expected = normalizeTlsFingerprint(expectedFingerprint);
  if (!expected) return false;
  try {
    const x509 = new crypto.X509Certificate(cert);
    const actual = normalizeTlsFingerprint(x509.fingerprint256);
    if (!actual) return false;
    return crypto.timingSafeEqual(Buffer.from(actual, 'hex'), Buffer.from(expected, 'hex'));
  } catch {
    return false;
  }
}

function normalizeHostKey(urlOrHost: string): string | undefined {
  const trimmed = urlOrHost.trim();
  if (!trimmed) return undefined;
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed)) {
    try {
      return new URL(trimmed).hostname.replace(/^\[|\]$/g, '').toLowerCase();
    } catch {
      return undefined;
    }
  }
  return trimmed.replace(/^\[|\]$/g, '').toLowerCase();
}

/**
 * In-memory registry of pinned leaf-certificate SHA-256 fingerprints, keyed by
 * normalized hostname/IP. Drives Electron's `session.setCertificateVerifyProc`.
 */
export class PinnedCertRegistry {
  private readonly pins = new Map<string, string>();

  pin(urlOrHost: string, fingerprint: string): boolean {
    const host = normalizeHostKey(urlOrHost);
    const normalized = normalizeTlsFingerprint(fingerprint);
    if (!host || !normalized) return false;
    this.pins.set(host, normalized);
    return true;
  }

  unpin(urlOrHost: string): void {
    const host = normalizeHostKey(urlOrHost);
    if (host) this.pins.delete(host);
  }

  get(urlOrHost: string): string | undefined {
    const host = normalizeHostKey(urlOrHost);
    return host ? this.pins.get(host) : undefined;
  }

  /**
   * Electron `setCertificateVerifyProc` verdict:
   * - `0`  accept (pinned host matched exact SHA-256)
   * - `-2` reject (pinned host presented a different certificate)
   * - `-3` defer to Chromium's default CA verification (unpinned host)
   */
  verify(hostname: string, certPem: string): 0 | -2 | -3 {
    const expected = this.get(hostname);
    if (!expected) return -3;
    return matchesPinnedCert(certPem, expected) ? 0 : -2;
  }
}

function verifyPinnedPeer(socket: tls.TLSSocket, expectedHex: string): Error | null {
  const peer = socket.getPeerCertificate(false);
  const raw = peer && peer.raw && peer.raw.length > 0 ? peer.raw : undefined;
  if (!raw) {
    return new Error('TLS pin mismatch: peer presented no certificate');
  }
  const actual = crypto.createHash('sha256').update(raw).digest('hex');
  const matched = crypto.timingSafeEqual(Buffer.from(actual, 'hex'), Buffer.from(expectedHex, 'hex'));
  if (!matched) {
    return new Error(`TLS pin mismatch: expected ${expectedHex.slice(0, 16)}…, got ${actual.slice(0, 16)}…`);
  }
  return null;
}

class PinnedHttpsAgent extends https.Agent {
  private readonly expectedHex: string;

  constructor(expectedHex: string) {
    super({ keepAlive: false, rejectUnauthorized: false });
    this.expectedHex = expectedHex;
  }

  override createConnection(
    options: https.RequestOptions,
    callback?: (err: Error | null, stream: Duplex) => void
  ): Duplex | null | undefined {
    const connectOpts: tls.ConnectionOptions = {
      ...(options as tls.ConnectionOptions),
      rejectUnauthorized: false
    };
    if (
      typeof connectOpts.servername === 'string' &&
      net.isIP(connectOpts.servername.replace(/^\[|\]$/g, '')) !== 0
    ) {
      delete connectOpts.servername;
    }
    const socket = tls.connect(connectOpts);

    if (!callback) {
      socket.once('secureConnect', () => {
        const err = verifyPinnedPeer(socket, this.expectedHex);
        if (err) socket.destroy(err);
      });
      return socket;
    }

    let settled = false;
    const finish = (err: Error | null): void => {
      if (settled) return;
      settled = true;
      socket.removeListener('secureConnect', onSecure);
      socket.removeListener('error', onError);
      socket.removeListener('close', onClose);
      if (err) {
        socket.on('error', () => {
          /* swallowed: propagated via callback(err) */
        });
        socket.destroy();
        callback(err, socket);
      } else {
        callback(null, socket);
      }
    };
    const onSecure = (): void => finish(verifyPinnedPeer(socket, this.expectedHex));
    const onError = (err: Error): void => finish(err);
    const onClose = (): void => finish(new Error('TLS connection closed before certificate verification'));

    socket.once('secureConnect', onSecure);
    socket.once('error', onError);
    socket.once('close', onClose);
    return undefined;
  }
}

/**
 * Build an `https.Agent` for `ws` / `https.request` that enforces an exact
 * SHA-256 leaf-certificate pin before releasing the socket to application writes.
 */
export function createPinnedHttpsAgent(expectedFingerprint: string): https.Agent {
  const expected = normalizeTlsFingerprint(expectedFingerprint);
  if (!expected) throw new Error('Invalid TLS certificate fingerprint');
  return new PinnedHttpsAgent(expected);
}
