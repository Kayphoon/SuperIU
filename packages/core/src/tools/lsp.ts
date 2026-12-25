import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs/promises';
import * as path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { tool } from 'ai';
import { z } from 'zod';
import { withResultLimit } from '../spillover.js';
import { intent, requireLocal, type FsToolOptions } from './shared.js';

const REQUEST_TIMEOUT_MS = 60_000;
/** Diagnostics are pushed in rounds (syntax, then types). They count as settled after this quiet spell. */
const DIAGNOSTICS_QUIET_MS = 1500;
const DIAGNOSTICS_TIMEOUT_MS = 20_000;
const MAX_LOCATIONS = 100;
const MAX_RESULT_CHARS = 30_000;

export interface LanguageServer {
  /** Language id by file extension. */
  languages: Record<string, string>;
  /** Commands to try, in order. */
  commands: string[][];
}

export const LANGUAGE_SERVERS: LanguageServer[] = [
  {
    languages: {
      '.ts': 'typescript', '.mts': 'typescript', '.cts': 'typescript', '.tsx': 'typescriptreact',
      '.js': 'javascript', '.mjs': 'javascript', '.cjs': 'javascript', '.jsx': 'javascriptreact'
    },
    commands: [['typescript-language-server', '--stdio']]
  },
  {
    languages: { '.py': 'python', '.pyi': 'python' },
    commands: [['pyright-langserver', '--stdio'], ['basedpyright-langserver', '--stdio'], ['pylsp']]
  },
  { languages: { '.go': 'go' }, commands: [['gopls']] },
  { languages: { '.rs': 'rust' }, commands: [['rust-analyzer']] },
  { languages: { '.swift': 'swift' }, commands: [['sourcekit-lsp']] },
  {
    languages: { '.c': 'c', '.h': 'c', '.cc': 'cpp', '.cpp': 'cpp', '.hpp': 'cpp', '.m': 'objective-c', '.mm': 'objective-cpp' },
    commands: [['clangd']]
  }
];

interface Position { line: number; character: number }
interface Range { start: Position; end: Position }
interface Location { uri: string; range: Range }
interface LocationLink { targetUri: string; targetSelectionRange: Range }
interface Diagnostic { range: Range; severity?: number; message: string; source?: string; code?: string | number }
interface DocumentSymbol {
  name: string;
  kind: number;
  selectionRange?: Range;
  location?: Location;
  containerName?: string;
  children?: DocumentSymbol[];
}

const SYMBOL_KINDS = [
  '', 'file', 'module', 'namespace', 'package', 'class', 'method', 'property', 'field', 'constructor',
  'enum', 'interface', 'function', 'variable', 'constant', 'string', 'number', 'boolean', 'array',
  'object', 'key', 'null', 'enum member', 'struct', 'event', 'operator', 'type parameter'
];

/** Find a server in the project's own `node_modules/.bin`, then on PATH. */
async function findCommand(commands: string[][], workspaceDir: string): Promise<string[] | undefined> {
  const dirs = [path.join(workspaceDir, 'node_modules', '.bin'), ...(process.env.PATH ?? '').split(path.delimiter)];
  const suffixes = process.platform === 'win32' ? ['.cmd', '.exe'] : [''];
  for (const [name, ...args] of commands) {
    for (const dir of dirs.filter(Boolean)) {
      for (const suffix of suffixes) {
        const file = path.join(dir, name + suffix);
        if (await fs.access(file, fs.constants.X_OK).then(() => true, () => false)) return [file, ...args];
      }
    }
  }
  return undefined;
}

/** One running language server, spoken to over stdio. */
class LanguageClient {
  private readonly child: ChildProcess;
  private readonly pending = new Map<number, { resolve(value: unknown): void; reject(err: Error): void }>();
  private readonly documents = new Map<string, { text: string; version: number }>();
  private readonly diagnostics = new Map<string, { items: Diagnostic[]; at: number }>();
  private buffer = Buffer.alloc(0);
  private nextId = 1;
  private pullsDiagnostics = false;
  private stderr = '';
  readonly ready: Promise<void>;
  exited = false;

  constructor(command: string[], private readonly workspaceDir: string) {
    const [file, ...args] = command;
    const windows = process.platform === 'win32';
    this.child = spawn(windows ? `"${file}"` : file, args, { cwd: workspaceDir, shell: windows, stdio: 'pipe' });
    const fail = (reason: string) => {
      this.exited = true;
      const error = new Error(`${path.basename(file)} stopped: ${this.stderr.trim().slice(-500) || reason}`);
      for (const { reject } of this.pending.values()) reject(error);
      this.pending.clear();
    };
    this.child.once('error', (err) => fail(err.message));
    this.child.once('exit', (code, signal) => fail(`exit ${code ?? signal}`));
    this.child.stdin!.on('error', () => {}); // The exit handler reports it.
    this.child.stderr!.on('data', (chunk) => (this.stderr = (this.stderr + chunk).slice(-2000)));
    this.child.stdout!.on('data', (chunk: Buffer) => this.receive(chunk));
    this.ready = this.initialize();
  }

  private async initialize(): Promise<void> {
    const uri = pathToFileURL(this.workspaceDir).href;
    const { capabilities } = (await this.request('initialize', {
      processId: process.pid,
      rootUri: uri,
      workspaceFolders: [{ uri, name: path.basename(this.workspaceDir) }],
      capabilities: {
        workspace: { workspaceFolders: true, configuration: true },
        textDocument: {
          definition: { linkSupport: true },
          references: {},
          hover: { contentFormat: ['markdown', 'plaintext'] },
          documentSymbol: { hierarchicalDocumentSymbolSupport: true },
          publishDiagnostics: {},
          diagnostic: {}
        }
      }
    })) as { capabilities: { diagnosticProvider?: unknown } };
    this.pullsDiagnostics = Boolean(capabilities.diagnosticProvider);
    this.send({ method: 'initialized', params: {} });
  }

  private send(message: object): void {
    const body = JSON.stringify({ jsonrpc: '2.0', ...message });
    this.child.stdin!.write(`Content-Length: ${Buffer.byteLength(body)}\r\n\r\n${body}`);
  }

  private receive(chunk: Buffer): void {
    this.buffer = Buffer.concat([this.buffer, chunk]);
    for (;;) {
      const header = this.buffer.indexOf('\r\n\r\n');
      if (header < 0) return;
      const length = Number(/content-length:\s*(\d+)/i.exec(this.buffer.toString('ascii', 0, header))?.[1] ?? 0);
      const end = header + 4 + length;
      if (this.buffer.length < end) return;
      const body = this.buffer.toString('utf-8', header + 4, end);
      this.buffer = this.buffer.subarray(end);
      this.handle(JSON.parse(body));
    }
  }

  private handle(message: { id?: number; method?: string; params?: any; result?: unknown; error?: { message: string } }): void {
    const { id, method, params } = message;
    if (method === 'textDocument/publishDiagnostics') {
      this.diagnostics.set(params.uri, { items: params.diagnostics, at: Date.now() });
    } else if (method && id !== undefined) {
      // Edits are the edit tool's job, so a server asking to apply one is refused.
      if (method === 'workspace/configuration') this.send({ id, result: params.items.map(() => null) });
      else if (method === 'workspace/applyEdit') this.send({ id, result: { applied: false } });
      else this.send({ id, result: null });
    } else if (id !== undefined) {
      const waiting = this.pending.get(id);
      this.pending.delete(id);
      if (message.error) waiting?.reject(new Error(message.error.message));
      else waiting?.resolve(message.result);
    }
  }

  async request(method: string, params: object, signal?: AbortSignal): Promise<unknown> {
    if (this.exited) throw new Error('The language server has stopped.');
    signal?.throwIfAborted();
    const id = this.nextId++;
    let cancel!: (reason: Error) => void;
    const onAbort = () => cancel(new Error('Stopped by the user'));
    const timer = setTimeout(
      () => cancel(new Error(`${method} took longer than ${REQUEST_TIMEOUT_MS / 1000}s`)),
      REQUEST_TIMEOUT_MS
    );
    signal?.addEventListener('abort', onAbort, { once: true });
    try {
      return await new Promise((resolve, reject) => {
        cancel = (reason) => {
          this.send({ method: '$/cancelRequest', params: { id } });
          reject(reason);
        };
        this.pending.set(id, { resolve, reject });
        this.send({ id, method, params });
      });
    } finally {
      clearTimeout(timer);
      signal?.removeEventListener('abort', onAbort);
      this.pending.delete(id);
    }
  }

  /** Open `file`, and bring every open document up to date with the disk. */
  async sync(file: string, languageId: string): Promise<string> {
    const uri = pathToFileURL(file).href;
    const text = await fs.readFile(file, 'utf-8');
    for (const [open, document] of this.documents) {
      const current = open === uri ? text : await fs.readFile(fileURLToPath(open), 'utf-8').catch(() => undefined);
      if (current === document.text) continue;
      this.diagnostics.delete(open);
      if (current === undefined) {
        this.documents.delete(open);
        this.send({ method: 'textDocument/didClose', params: { textDocument: { uri: open } } });
        continue;
      }
      document.text = current;
      document.version++;
      this.send({
        method: 'textDocument/didChange',
        params: { textDocument: { uri: open, version: document.version }, contentChanges: [{ text: current }] }
      });
    }
    if (!this.documents.has(uri)) {
      this.documents.set(uri, { text, version: 1 });
      this.send({ method: 'textDocument/didOpen', params: { textDocument: { uri, languageId, version: 1, text } } });
    }
    return uri;
  }

  async diagnose(uri: string, signal?: AbortSignal): Promise<Diagnostic[]> {
    if (this.pullsDiagnostics) {
      const report = (await this.request('textDocument/diagnostic', { textDocument: { uri } }, signal)) as {
        items?: Diagnostic[];
      };
      return report.items ?? [];
    }
    const deadline = Date.now() + DIAGNOSTICS_TIMEOUT_MS;
    while (Date.now() < deadline) {
      const latest = this.diagnostics.get(uri);
      if (latest && Date.now() - latest.at >= DIAGNOSTICS_QUIET_MS) return latest.items;
      if (this.exited) throw new Error('The language server has stopped.');
      signal?.throwIfAborted();
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    const latest = this.diagnostics.get(uri);
    if (!latest) throw new Error('The language server reported nothing in time. It may still be loading the project.');
    return latest.items;
  }

  close(): void {
    this.child.kill();
  }
}

/** Language servers of one workspace, started on first use and kept for later calls. */
export class LanguageServers {
  private readonly clients = new Map<LanguageServer, LanguageClient>();
  private readonly onExit = () => this.close();

  constructor(private readonly servers: LanguageServer[] = LANGUAGE_SERVERS) {}

  async clientFor(file: string, workspaceDir: string): Promise<{ client: LanguageClient; languageId: string }> {
    const extension = path.extname(file).toLowerCase();
    const server = this.servers.find(({ languages }) => languages[extension]);
    if (!server) throw new Error(`No language server is known for ${extension || 'files without an extension'}.`);

    let client = this.clients.get(server);
    if (!client || client.exited) {
      const command = await findCommand(server.commands, workspaceDir);
      if (!command) {
        const names = server.commands.map(([name]) => name).join(' or ');
        throw new Error(`${names} is not installed. Use grep instead, or ask the user to install it.`);
      }
      if (!this.clients.size) process.on('exit', this.onExit);
      client = new LanguageClient(command, workspaceDir);
      this.clients.set(server, client);
    }
    try {
      await client.ready;
    } catch (err) {
      client.close();
      this.clients.delete(server);
      throw err;
    }
    return { client, languageId: server.languages[extension] };
  }

  close(): void {
    for (const client of this.clients.values()) client.close();
    this.clients.clear();
    process.off('exit', this.onExit);
  }
}

/** Column of `symbol` on a 1-based line, as LSP counts it. */
function locate(text: string, line: number | undefined, symbol: string | undefined): Position {
  if (!line || !symbol) throw new Error('This action needs line and symbol.');
  const content = text.split(/\r?\n/)[line - 1];
  if (content === undefined) throw new Error(`Line ${line} is past the end of the file.`);
  const escaped = symbol.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const whole = new RegExp(`(?<![\\w$])${escaped}(?![\\w$])`).exec(content);
  const character = whole?.index ?? content.indexOf(symbol);
  if (character < 0) throw new Error(`'${symbol}' is not on line ${line}: ${content.trim().slice(0, 200)}`);
  return { line: line - 1, character };
}

function hoverText(contents: unknown): string {
  if (Array.isArray(contents)) return contents.map(hoverText).filter(Boolean).join('\n\n');
  if (contents && typeof contents === 'object') return String((contents as { value?: unknown }).value ?? '');
  return typeof contents === 'string' ? contents : '';
}

export function createLspTool(options: FsToolOptions & { languageServers: LanguageServers }) {
  return withResultLimit(
    tool({
      description:
        'Ask the language server about code: where a symbol is defined or used, its type, the symbols in a file, or a file\'s errors. ' +
        'More exact than grep for names that occur in several places. Works only where the server for that language is installed.',
      parameters: z.object({
        description: intent,
        action: z.enum(['definition', 'references', 'hover', 'symbols', 'diagnostics']),
        path: z.string().describe('File to ask about'),
        line: z.number().int().min(1).optional().describe('1-based line of the symbol, for definition, references and hover'),
        symbol: z.string().optional().describe('The symbol as written on that line')
      }),
      execute: async ({ action, path: target, line, symbol }) => {
        const context = requireLocal(options, 'lsp');
        const file = context.resolvePath(target);
        const text = await fs.readFile(file, 'utf-8');
        const position = action === 'symbols' || action === 'diagnostics' ? undefined : locate(text, line, symbol);

        const signal = options.getSignal?.();
        const { client, languageId } = await options.languageServers.clientFor(file, context.workspaceDir);
        const uri = await client.sync(file, languageId);
        const textDocument = { uri };

        const display = (location: string) => {
          if (!location.startsWith('file:')) return location;
          const absolute = fileURLToPath(location);
          const relative = path.relative(context.workspaceDir, absolute);
          return relative.startsWith('..') || path.isAbsolute(relative) ? absolute : relative;
        };

        if (action === 'diagnostics') {
          const items = await client.diagnose(uri, signal);
          if (!items.length) return 'No problems reported.';
          return items
            .sort((a, b) => (a.severity ?? 1) - (b.severity ?? 1))
            .map(({ range, severity = 1, message, source, code }) => {
              const level = ['', 'error', 'warning', 'info', 'hint'][severity];
              const origin = [source, code].filter((part) => part !== undefined).join(' ');
              return `${display(uri)}:${range.start.line + 1}:${range.start.character + 1} ${level}: ${message}${origin ? ` (${origin})` : ''}`;
            })
            .join('\n');
        }

        if (action === 'symbols') {
          const symbols = (await client.request('textDocument/documentSymbol', { textDocument }, signal)) as
            | DocumentSymbol[]
            | null;
          const rows: string[] = [];
          const lineOf = ({ selectionRange, location }: DocumentSymbol) =>
            (selectionRange ?? location?.range)?.start.line ?? 0;
          const visit = (items: DocumentSymbol[], depth: number) => {
            for (const item of [...items].sort((a, b) => lineOf(a) - lineOf(b))) {
              const { name, kind, children } = item;
              const at = lineOf(item);
              rows.push(`${'  '.repeat(depth)}${at + 1}: ${SYMBOL_KINDS[kind] ?? 'symbol'} ${name}`);
              if (children) visit(children, depth + 1);
            }
          };
          visit(symbols ?? [], 0);
          return rows.join('\n') || 'No symbols found.';
        }

        if (action === 'hover') {
          const hover = (await client.request('textDocument/hover', { textDocument, position }, signal)) as {
            contents?: unknown;
          } | null;
          return hoverText(hover?.contents).trim() || 'Nothing is known about this symbol.';
        }

        const answer = (await client.request(
          `textDocument/${action}`,
          { textDocument, position, ...(action === 'references' ? { context: { includeDeclaration: true } } : {}) },
          signal
        )) as Location | (Location | LocationLink)[] | null;
        const locations = (Array.isArray(answer) ? answer : answer ? [answer] : []).map((item) =>
          'targetUri' in item ? { uri: item.targetUri, range: item.targetSelectionRange } : item
        );
        if (!locations.length) return action === 'definition' ? 'No definition found.' : 'No references found.';

        const sources = new Map<string, string[]>();
        const rows: string[] = [];
        for (const { uri: found, range } of locations.slice(0, MAX_LOCATIONS)) {
          if (!sources.has(found)) {
            const content = found.startsWith('file:')
              ? await fs.readFile(fileURLToPath(found), 'utf-8').catch(() => '')
              : '';
            sources.set(found, content.split(/\r?\n/));
          }
          const source = sources.get(found)![range.start.line]?.trim().slice(0, 200) ?? '';
          rows.push(`${display(found)}:${range.start.line + 1}: ${source}`);
        }
        if (locations.length > MAX_LOCATIONS) rows.push(`[${MAX_LOCATIONS} of ${locations.length} shown]`);
        return rows.join('\n');
      }
    }),
    MAX_RESULT_CHARS
  );
}
