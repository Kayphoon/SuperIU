/**
 * Built-in TLS certificate management for `superiu-server`.
 *
 * Allows direct HTTPS/WSS access to a VPS identified by a bare public IP
 * without requiring a domain name or reverse proxy. Certificates are generated
 * in pure Node `crypto` (ECDSA P-256, X.509 v3 with IP/DNS SANs) so standalone
 * binaries have zero external `openssl` dependency.
 */

import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as https from 'node:https';
import * as net from 'node:net';
import * as path from 'node:path';
import type { Duplex } from 'node:stream';
import * as tls from 'node:tls';

const CERT_DIR_MODE = 0o700;
const KEY_FILE_MODE = 0o600;
const CERT_FILE_MODE = 0o644;
const DEFAULT_VALID_DAYS = 825;
const RENEW_BEFORE_MS = 30 * 24 * 60 * 60 * 1000;

export interface TlsMaterial {
  certPem: string;
  keyPem: string;
  /** Lowercase 64-char hex SHA-256 fingerprint of the leaf certificate DER. */
  fingerprint256: string;
  selfSigned: boolean;
}

export interface AutoTlsDecision {
  enabled: boolean;
  hosts: string[];
}

/** Normalize a SHA-256 fingerprint (`AA:BB:...` or `aabb...`) to 64 lowercase hex chars. */
export function normalizeTlsFingerprint(raw: string | undefined): string | undefined {
  if (typeof raw !== 'string') return undefined;
  const cleaned = raw.replace(/[:\s-]/g, '').toLowerCase();
  return /^[0-9a-f]{64}$/.test(cleaned) ? cleaned : undefined;
}

/** Compute normalized SHA-256 fingerprint from a PEM certificate or raw DER buffer. */
export function certFingerprint256(cert: string | Buffer): string {
  const x509 = new crypto.X509Certificate(cert);
  const normalized = normalizeTlsFingerprint(x509.fingerprint256);
  if (!normalized) throw new Error('Failed to derive SHA-256 certificate fingerprint');
  return normalized;
}

/** Constant-time check that a PEM/DER certificate matches the expected SHA-256 fingerprint. */
export function matchesTlsFingerprint(cert: string | Buffer, expectedFingerprint: string): boolean {
  const expected = normalizeTlsFingerprint(expectedFingerprint);
  if (!expected) return false;
  try {
    const actual = certFingerprint256(cert);
    return crypto.timingSafeEqual(Buffer.from(actual, 'hex'), Buffer.from(expected, 'hex'));
  } catch {
    return false;
  }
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
      net.isIP(stripBrackets(connectOpts.servername)) !== 0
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

/**
 * Create an `https.Agent` that pins the peer leaf certificate to `expectedFingerprint`.
 *
 * Self-signed IP certificates fail default CA validation before `checkServerIdentity`,
 * so verification disables CA chain validation and enforces an exact SHA-256 DER match
 * on the TLS socket upon `secureConnect` BEFORE handing the socket to HTTP/WS callers.
 */
export function createPinnedHttpsAgent(expectedFingerprint: string): https.Agent {
  const expected = normalizeTlsFingerprint(expectedFingerprint);
  if (!expected) throw new Error('Invalid TLS certificate fingerprint');
  return new PinnedHttpsAgent(expected);
}

function stripBrackets(hostname: string): string {
  return hostname.replace(/^\[|\]$/g, '');
}

function isLoopbackAddress(host: string): boolean {
  const value = stripBrackets(host.trim().toLowerCase());
  if (value === 'localhost' || value === '::1') return true;
  if (value.startsWith('::ffff:127.')) return true;
  return /^127\./.test(value);
}

function isWildcardHost(host: string): boolean {
  const value = stripBrackets(host.trim().toLowerCase());
  return value === '0.0.0.0' || value === '::' || value === '';
}

function effectivePort(url: URL): number {
  if (url.port) return Number.parseInt(url.port, 10);
  return url.protocol === 'https:' ? 443 : 80;
}

/**
 * Decide whether the TCP listener should serve TLS.
 *
 * - Explicit `false` disables TLS.
 * - Explicit `true` (or custom cert/key paths) enables TLS.
 * - Auto mode (`undefined`) enables built-in self-signed TLS only when the TCP
 *   listener is non-loopback and `advertiseUrl` is an `https://<ip>:<port>` whose
 *   port matches the daemon's own TCP port (indicating direct bare-IP access
 *   rather than a reverse proxy on another port or domain).
 */
export function resolveTlsActivation(options: {
  advertiseUrl?: string;
  host: string;
  port: number;
  explicitTls?: boolean;
  certPath?: string;
  keyPath?: string;
}): AutoTlsDecision {
  const hosts = new Set<string>(['127.0.0.1', 'localhost']);
  const addHost = (candidate: string | undefined): void => {
    if (!candidate) return;
    const clean = stripBrackets(candidate.trim());
    if (!clean || isWildcardHost(clean)) return;
    hosts.add(clean);
  };

  let parsedAdv: URL | null = null;
  if (options.advertiseUrl) {
    try {
      parsedAdv = new URL(options.advertiseUrl);
      addHost(parsedAdv.hostname);
    } catch {
      parsedAdv = null;
    }
  }
  addHost(options.host);

  if (options.certPath && options.keyPath) {
    return { enabled: true, hosts: [...hosts] };
  }
  if (options.explicitTls === false) {
    return { enabled: false, hosts: [] };
  }
  if (options.explicitTls === true) {
    return { enabled: true, hosts: [...hosts] };
  }

  if (isLoopbackAddress(options.host) || options.port <= 0 || !parsedAdv) {
    return { enabled: false, hosts: [] };
  }

  const advHost = stripBrackets(parsedAdv.hostname);
  const isPublicIp = net.isIP(advHost) !== 0 && !isLoopbackAddress(advHost);
  if (parsedAdv.protocol === 'https:' && isPublicIp && effectivePort(parsedAdv) === options.port) {
    return { enabled: true, hosts: [...hosts] };
  }

  return { enabled: false, hosts: [] };
}

// ---------------------------------------------------------------------------
// Minimal ASN.1 DER encoder for self-signed ECDSA P-256 X.509 v3 certificates
// ---------------------------------------------------------------------------

function derLength(len: number): Buffer {
  if (len < 0x80) return Buffer.from([len]);
  const bytes: number[] = [];
  let n = len;
  while (n > 0) {
    bytes.unshift(n & 0xff);
    n >>= 8;
  }
  return Buffer.from([0x80 | bytes.length, ...bytes]);
}

function derTag(tag: number, content: Buffer): Buffer {
  return Buffer.concat([Buffer.from([tag]), derLength(content.length), content]);
}

function derSeq(items: Buffer[]): Buffer {
  return derTag(0x30, Buffer.concat(items));
}

function derSet(items: Buffer[]): Buffer {
  return derTag(0x31, Buffer.concat(items));
}

function derInteger(bytes: Buffer): Buffer {
  let start = 0;
  while (start < bytes.length - 1 && bytes[start] === 0) start += 1;
  let body = bytes.subarray(start);
  if ((body[0] ?? 0) & 0x80) {
    body = Buffer.concat([Buffer.from([0x00]), body]);
  }
  return derTag(0x02, body);
}

function derOid(oid: string): Buffer {
  const parts = oid.split('.').map((part) => Number.parseInt(part, 10));
  if (parts.length < 2) throw new Error(`Invalid OID: ${oid}`);
  const out: number[] = [(parts[0] ?? 0) * 40 + (parts[1] ?? 0)];
  for (let i = 2; i < parts.length; i += 1) {
    let val = parts[i] ?? 0;
    const enc: number[] = [val & 0x7f];
    val >>>= 7;
    while (val > 0) {
      enc.unshift((val & 0x7f) | 0x80);
      val >>>= 7;
    }
    out.push(...enc);
  }
  return derTag(0x06, Buffer.from(out));
}

function derBitString(bytes: Buffer, unusedBits = 0): Buffer {
  return derTag(0x03, Buffer.concat([Buffer.from([unusedBits]), bytes]));
}

function derOctetString(bytes: Buffer): Buffer {
  return derTag(0x04, bytes);
}

function derUtf8String(value: string): Buffer {
  return derTag(0x0c, Buffer.from(value, 'utf-8'));
}

function derTime(date: Date): Buffer {
  const pad = (n: number, w = 2): string => String(n).padStart(w, '0');
  const year = date.getUTCFullYear();
  const body =
    `${pad(date.getUTCMonth() + 1)}${pad(date.getUTCDate())}` +
    `${pad(date.getUTCHours())}${pad(date.getUTCMinutes())}${pad(date.getUTCSeconds())}Z`;
  if (year >= 1950 && year <= 2049) {
    return derTag(0x17, Buffer.from(`${pad(year % 100)}${body}`, 'ascii'));
  }
  return derTag(0x18, Buffer.from(`${pad(year, 4)}${body}`, 'ascii'));
}

function ipv4ToBytes(ip: string): Buffer {
  return Buffer.from(ip.split('.').map((octet) => Number.parseInt(octet, 10)));
}

function ipv6ToBytes(ip: string): Buffer {
  const normalized = stripBrackets(ip);
  const halves = normalized.split('::');
  const left = halves[0] ? halves[0].split(':').filter(Boolean) : [];
  const right = halves[1] ? halves[1].split(':').filter(Boolean) : [];

  const expandPart = (tokens: string[]): number[] => {
    const out: number[] = [];
    for (const token of tokens) {
      if (token.includes('.')) {
        const v4 = ipv4ToBytes(token);
        out.push(((v4[0] ?? 0) << 8) | (v4[1] ?? 0), ((v4[2] ?? 0) << 8) | (v4[3] ?? 0));
      } else {
        out.push(Number.parseInt(token, 16));
      }
    }
    return out;
  };

  const leftWords = expandPart(left);
  const rightWords = expandPart(right);
  const missing = halves.length > 1 ? 8 - (leftWords.length + rightWords.length) : 0;
  const words = [...leftWords, ...new Array<number>(Math.max(0, missing)).fill(0), ...rightWords];
  const buf = Buffer.alloc(16);
  for (let i = 0; i < 8; i += 1) {
    buf.writeUInt16BE(words[i] ?? 0, i * 2);
  }
  return buf;
}

function derSanExtension(hosts: string[]): Buffer {
  const entries: Buffer[] = [];
  const seen = new Set<string>();
  for (const raw of hosts) {
    const host = stripBrackets(raw.trim());
    if (!host || isWildcardHost(host) || seen.has(host.toLowerCase())) continue;
    seen.add(host.toLowerCase());
    const ipType = net.isIP(host);
    if (ipType === 4) {
      entries.push(derTag(0x87, ipv4ToBytes(host)));
    } else if (ipType === 6) {
      entries.push(derTag(0x87, ipv6ToBytes(host)));
    } else {
      entries.push(derTag(0x82, Buffer.from(host, 'ascii')));
    }
  }
  return derSeq([derOid('2.5.29.17'), derOctetString(derSeq(entries))]);
}

function toPem(label: string, der: Buffer): string {
  const b64 = der.toString('base64');
  const lines = b64.match(/.{1,64}/g) ?? [];
  return `-----BEGIN ${label}-----\n${lines.join('\n')}\n-----END ${label}-----\n`;
}

/** Generate a self-signed ECDSA P-256 X.509 v3 certificate covering `hosts`. */
export function generateSelfSignedCert(options: {
  hosts: string[];
  validDays?: number;
  now?: Date;
}): TlsMaterial {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
  const now = options.now ?? new Date();
  const notBefore = new Date(now.getTime() - 5 * 60 * 1000);
  const notAfter = new Date(now.getTime() + (options.validDays ?? DEFAULT_VALID_DAYS) * 24 * 60 * 60 * 1000);

  const serial = crypto.randomBytes(16);
  serial[0] = (serial[0] ?? 0) & 0x7f;
  if (serial[0] === 0) serial[0] = 1;

  // ecdsa-with-SHA256: 1.2.840.10045.4.3.2
  const sigAlg = derSeq([derOid('1.2.840.10045.4.3.2')]);
  const name = derSeq([derSet([derSeq([derOid('2.5.4.3'), derUtf8String('SuperIU Server')])])]);
  const spki = publicKey.export({ type: 'spki', format: 'der' }) as Buffer;

  const extensions = derSeq([
    // basicConstraints (critical, CA:FALSE)
    derSeq([derOid('2.5.29.19'), derTag(0x01, Buffer.from([0xff])), derOctetString(derSeq([]))]),
    // keyUsage (critical, digitalSignature)
    derSeq([
      derOid('2.5.29.15'),
      derTag(0x01, Buffer.from([0xff])),
      derOctetString(derBitString(Buffer.from([0x80]), 7))
    ]),
    // extKeyUsage (id-kp-serverAuth)
    derSeq([derOid('2.5.29.37'), derOctetString(derSeq([derOid('1.3.6.1.5.5.7.3.1')]))]),
    // subjectAltName
    derSanExtension(options.hosts.length > 0 ? options.hosts : ['127.0.0.1', 'localhost'])
  ]);

  const tbsCertificate = derSeq([
    derTag(0xa0, derInteger(Buffer.from([2]))), // version = v3 (2)
    derInteger(serial),
    sigAlg,
    name, // issuer
    derSeq([derTime(notBefore), derTime(notAfter)]),
    name, // subject
    spki,
    derTag(0xa3, extensions)
  ]);

  const signature = crypto.sign('sha256', tbsCertificate, privateKey);
  const certDer = derSeq([tbsCertificate, sigAlg, derBitString(signature)]);
  const certPem = toPem('CERTIFICATE', certDer);
  const keyPem = privateKey.export({ type: 'pkcs8', format: 'pem' }).toString();
  const fingerprint256 = certFingerprint256(certPem);

  return { certPem, keyPem, fingerprint256, selfSigned: true };
}

function certCoversHosts(x509: crypto.X509Certificate, hosts: string[]): boolean {
  const san = x509.subjectAltName ?? '';
  for (const raw of hosts) {
    const host = stripBrackets(raw.trim());
    if (!host || isWildcardHost(host)) continue;
    const ipType = net.isIP(host);
    if (ipType === 4 || ipType === 6) {
      if (!x509.checkIP(host)) return false;
    } else if (!x509.checkHost(host) && !san.includes(`DNS:${host}`)) {
      return false;
    }
  }
  return true;
}

/**
 * Load user-provided TLS credentials or load/generate a persistent self-signed
 * certificate under `<workspaceDir>/.superiu/tls/`.
 */
export function ensureTlsCredentials(options: {
  workspaceDir: string;
  hosts: string[];
  certPath?: string;
  keyPath?: string;
}): TlsMaterial {
  if (options.certPath || options.keyPath) {
    if (!options.certPath || !options.keyPath) {
      throw new Error('Both --tls-cert and --tls-key must be provided together');
    }
    const certPem = fs.readFileSync(options.certPath, 'utf-8');
    const keyPem = fs.readFileSync(options.keyPath, 'utf-8');
    return {
      certPem,
      keyPem,
      fingerprint256: certFingerprint256(certPem),
      selfSigned: false
    };
  }

  const tlsDir = path.join(options.workspaceDir, '.superiu', 'tls');
  const certFile = path.join(tlsDir, 'server.crt');
  const keyFile = path.join(tlsDir, 'server.key');

  try {
    if (fs.existsSync(certFile) && fs.existsSync(keyFile)) {
      const certPem = fs.readFileSync(certFile, 'utf-8');
      const keyPem = fs.readFileSync(keyFile, 'utf-8');
      const x509 = new crypto.X509Certificate(certPem);
      const validToMs = Date.parse(x509.validTo);
      if (
        Number.isFinite(validToMs) &&
        validToMs - Date.now() > RENEW_BEFORE_MS &&
        certCoversHosts(x509, options.hosts)
      ) {
        return {
          certPem,
          keyPem,
          fingerprint256: certFingerprint256(certPem),
          selfSigned: true
        };
      }
    }
  } catch {
    // Regenerate when existing files are unreadable or corrupt.
  }

  const generated = generateSelfSignedCert({ hosts: options.hosts });
  fs.mkdirSync(tlsDir, { recursive: true, mode: CERT_DIR_MODE });
  try {
    fs.chmodSync(tlsDir, CERT_DIR_MODE);
  } catch {
    // Best effort on filesystems without POSIX modes.
  }

  const tmpKey = `${keyFile}.${process.pid}.tmp`;
  const tmpCert = `${certFile}.${process.pid}.tmp`;
  fs.writeFileSync(tmpKey, generated.keyPem, { encoding: 'utf-8', mode: KEY_FILE_MODE });
  fs.writeFileSync(tmpCert, generated.certPem, { encoding: 'utf-8', mode: CERT_FILE_MODE });
  try {
    fs.chmodSync(tmpKey, KEY_FILE_MODE);
    fs.chmodSync(tmpCert, CERT_FILE_MODE);
  } catch {
    // Best effort.
  }
  fs.renameSync(tmpKey, keyFile);
  fs.renameSync(tmpCert, certFile);

  return generated;
}
