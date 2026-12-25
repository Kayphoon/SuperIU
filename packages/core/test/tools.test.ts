import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ContextCompactor } from '../src/context/compactor.js';
import type { ContextMessage } from '../src/context/types.js';
import { AutoReviewer } from '../src/review/reviewer.js';
import { checkRules, deriveSuggestedPattern, matchesPattern } from '../src/review/rules.js';
import type { PermissionVerdict } from '../src/review/types.js';
import { applyEdits, BackgroundJobs, createTools, globToRegExp, LanguageServers } from '../src/tools/index.js';

/** Denied by the rules for the word `mkfs`, yet harmless should it ever run. */
const DENIED_COMMAND = 'echo ran # mkfs';

let dir: string;
let jobs: BackgroundJobs;
let servers: LanguageServers;

beforeEach(() => {
  dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-tools-')));
  jobs = new BackgroundJobs({ workspaceDir: dir, spilloverDir: path.join(dir, '.spill') });
  servers = new LanguageServers();
});

afterEach(() => {
  jobs.close();
  servers.close();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  fs.rmSync(dir, { recursive: true, force: true });
});

const write = (file: string, content: string) => {
  fs.mkdirSync(path.dirname(path.join(dir, file)), { recursive: true });
  fs.writeFileSync(path.join(dir, file), content);
};
const read = (file: string) => fs.readFileSync(path.join(dir, file), 'utf-8');

/** Run a tool the way the engine does: plain arguments in, text out. */
function run(name: string, args: object, options: Parameters<typeof createTools>[0] = {}): Promise<string> {
  const tools = createTools({
    workspaceDir: dir,
    spilloverDir: path.join(dir, '.spill'),
    jobs,
    languageServers: servers,
    ...options
  }) as unknown as Record<string, { execute(args: object, context: object): Promise<string> }>;
  return tools[name].execute(args, { toolCallId: 'call-1', messages: [] });
}

describe('edit_file', () => {
  it('replaces several places at once, each matched against the original', async () => {
    write('a.ts', 'one\ntwo\nthree\n');
    const result = await run('edit_file', {
      path: 'a.ts',
      edits: [
        { old_text: 'three', new_text: 'two' },
        { old_text: 'two', new_text: '2\n2b' }
      ]
    });
    expect(read('a.ts')).toBe('one\n2\n2b\ntwo\n');
    expect(result).toContain('2 replacement(s) at line 2, 4');
  });

  it.each([
    ['is missing', [{ old_text: 'nope', new_text: 'x' }], /not found/],
    ['occurs twice', [{ old_text: 'a', new_text: 'x' }], /more than once/],
    ['occurs twice, overlapping', [{ old_text: 'bab', new_text: 'x' }], /more than once/],
    ['is empty', [{ old_text: '', new_text: 'x' }], /empty/],
    ['changes nothing', [{ old_text: 'c', new_text: 'c' }], /changes nothing/],
    ['overlaps another', [{ old_text: 'bc', new_text: 'x' }, { old_text: 'cd', new_text: 'y' }], /overlap/]
  ])('leaves the file alone when old_text %s', async (_name, edits, message) => {
    write('a.txt', 'ababab\nbcd\n');
    await expect(run('edit_file', { path: 'a.txt', edits })).rejects.toThrow(message);
    expect(read('a.txt')).toBe('ababab\nbcd\n');
  });

  it('keeps CRLF, a BOM and special characters', () => {
    expect(applyEdits('\uFEFFa\r\nb\r\nc', [{ old_text: 'a\nb', new_text: 'x\ny\nz' }]).content).toBe(
      '\uFEFFx\r\ny\r\nz\r\nc'
    );
    expect(applyEdits('f(a[0]) + $1', [{ old_text: '(a[0])', new_text: '($&)' }]).content).toBe('f($&) + $1');
  });

  it('refuses a file that is not UTF-8 instead of rewriting its bytes', async () => {
    const gbk = Buffer.from([0xc4, 0xe3, 0xba, 0xc3, 0x20, 0x61]);
    fs.writeFileSync(path.join(dir, 'gbk.txt'), gbk);
    await expect(
      run('edit_file', { path: 'gbk.txt', edits: [{ old_text: 'a', new_text: 'b' }] })
    ).rejects.toThrow(/not UTF-8/);
    expect(fs.readFileSync(path.join(dir, 'gbk.txt'))).toEqual(gbk);
  });

  it('runs then_run after the edit', async () => {
    write('a.txt', 'before');
    const result = await run('edit_file', {
      path: 'a.txt',
      edits: [{ old_text: 'before', new_text: 'after' }],
      then_run: 'cat a.txt'
    });
    expect(result).toContain('[then_run: cat a.txt]\nafter');
  });
});

describe('read_file', () => {
  const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i + 1}`).join('\n') + '\n';

  it('reads 300 lines and says where to go on', async () => {
    write('long.txt', lines(700));
    const first = await run('read_file', { path: 'long.txt', offset: 1, limit: 300 });
    expect(first).toContain('300: line 300');
    expect(first).toMatch(/\[Lines 1-300 of 700\. Continue with offset=301\.\]$/);
    const last = await run('read_file', { path: 'long.txt', offset: 601, limit: 300 });
    expect(last).toMatch(/700: line 700$/);
  });

  it('stops at the size cap on a whole line, and cuts an endless one', async () => {
    write('wide.txt', `${'x'.repeat(1500)}\n`.repeat(100));
    const wide = await run('read_file', { path: 'wide.txt', offset: 1, limit: 300 });
    expect(wide.length).toBeLessThan(51_000);
    expect(wide).toMatch(/Continue with offset=34\.\]$/);
    write('min.js', 'y'.repeat(200_000));
    expect(await run('read_file', { path: 'min.js', offset: 1, limit: 300 })).toMatch(/… \[line cut, 200000 chars\]$/);
  });

  it('names a binary file and an offset past the end', async () => {
    write('bin', 'a\0b');
    expect(await run('read_file', { path: 'bin', offset: 1, limit: 10 })).toContain('binary');
    write('short.txt', 'a\nb\n');
    expect(await run('read_file', { path: 'short.txt', offset: 9, limit: 10 })).toContain('has 2 lines');
  });
});

describe('globToRegExp', () => {
  it.each([
    ['*.ts', 'src/deep/a.ts', true],
    ['*.ts', 'src/a.tsx', false],
    ['src/*.ts', 'src/a.ts', true],
    ['src/*.ts', 'src/deep/a.ts', false],
    ['src/*.ts', 'pkg/src/a.ts', false],
    ['./src/**/*.{ts,tsx}', 'src/a.ts', true],
    ['src/**/*.{ts,tsx}', 'src/x/y/a.tsx', true],
    ['**/test/**', 'a/test/b/c.js', true],
    ['src/', 'src/x/a.js', true],
    ['[!a]?.md', 'bc.md', true],
    ['[!a]?.md', 'ac.md', false],
    ['a+b.txt', 'a+b.txt', true]
  ])('%s on %s is %s', (glob, file, expected) => {
    expect(globToRegExp(glob).test(file)).toBe(expected);
  });
});

// ripgrep where it is installed, and the JavaScript search everywhere else.
describe.each(['ripgrep', 'no ripgrep'])('grep and glob with %s', (mode) => {
  beforeEach(() => {
    if (mode === 'no ripgrep') {
      const bin = path.join(dir, '.bin');
      fs.mkdirSync(bin);
      const git = execFileSync('which', ['git'], { encoding: 'utf-8' }).trim();
      fs.symlinkSync(git, path.join(bin, 'git'));
      vi.stubEnv('PATH', bin);
    }
    execFileSync('git', ['init', '-q'], { cwd: dir });
    write('.gitignore', 'build/\n.spill/\n.bin/\n');
    write('src/a.ts', 'const alpha = 1;\nconst beta = alpha;\n\nexport { beta };\n');
    write('src/b.md', '# Alpha\n');
    write('build/out.ts', 'const alpha = 0;\n');
    write('.config/x.ts', 'alpha\n');
  });

  it('finds matches with path and line, and leaves out ignored files', async () => {
    expect(await run('grep', { pattern: '\\balpha\\b' })).toBe(
      '.config/x.ts:1:alpha\nsrc/a.ts:1:const alpha = 1;\nsrc/a.ts:2:const beta = alpha;'
    );
  });

  it('honours glob, ignore_case, literal, context and a single file', async () => {
    expect(await run('grep', { pattern: 'alpha', glob: '*.md', ignore_case: true })).toBe('src/b.md:1:# Alpha');
    expect(await run('grep', { pattern: 'export {', literal: true, context: 1 })).toBe(
      'src/a.ts-3-\nsrc/a.ts:4:export { beta };'
    );
    expect(await run('grep', { pattern: 'beta =', path: 'src/a.ts' })).toBe('src/a.ts:2:const beta = alpha;');
    expect(await run('grep', { pattern: 'nothing here' })).toBe('No matches found.');
  });

  it('stops at the limit and says so', async () => {
    const result = await run('grep', { pattern: 'alpha', path: 'src', limit: 1 });
    expect(result).toBe('src/a.ts:1:const alpha = 1;\n[Stopped at 1 matches. Raise limit or narrow the pattern.]');
  });

  it('searches an ignored folder when it is named', async () => {
    expect(await run('grep', { pattern: 'alpha', path: 'build' })).toBe('build/out.ts:1:const alpha = 0;');
    expect(await run('glob', { pattern: '*.ts', path: 'build' })).toBe('build/out.ts');
  });

  it('never returns the contents of credential files', async () => {
    write('.ssh/id_rsa', 'alpha secret\n');
    expect(await run('grep', { pattern: 'secret' })).toBe('No matches found.');
  });

  it('reports an invalid pattern', async () => {
    await expect(run('grep', { pattern: '(' })).rejects.toThrow();
  });

  it('lists files newest first', async () => {
    fs.utimesSync(path.join(dir, '.config/x.ts'), 1, 1);
    expect(await run('glob', { pattern: '**/*.ts' })).toBe('src/a.ts\n.config/x.ts');
    expect(await run('glob', { pattern: '*.none' })).toBe('No files found.');
  });
});

it('gives up on a pattern that backtracks forever', async () => {
  vi.stubEnv('PATH', path.join(dir, 'empty'));
  write('a.txt', `${'a'.repeat(60)}b\n`);
  await expect(run('grep', { pattern: '(a+)+$' })).rejects.toThrow(/too long/);
});

describe('bash, background jobs and wait', () => {
  it('stops at the timeout it was given', async () => {
    const result = await run('bash', { command: 'echo start; sleep 20', timeout: 1 });
    expect(result).toContain('timed out after 1 seconds');
    expect(result).toContain('start');
  });

  it('runs in the background and returns the output once finished', async () => {
    const started = await run('bash', { command: 'echo one; sleep 0.3; echo two; exit 3', background: true });
    expect(started).toContain('[job-1 running');
    const result = await run('wait', { job_id: 'job-1', timeout: 10 });
    expect(result).toContain('finished (exit code 3)');
    expect(result).toContain('one\ntwo');
  });

  it('looks at a job that keeps running, then stops its whole process tree', { timeout: 20_000 }, async () => {
    await run('bash', { command: 'echo ready; sleep 60 & echo $! > pid; wait', background: true });
    expect(await run('wait', { timeout: 0.5 })).toMatch(/\[job-1 running[\s\S]*ready/);
    expect(await run('wait', { job_id: 'job-1', stop: true })).toContain('finished (signal SIGTERM)');
    await expect.poll(() => {
      try {
        return process.kill(Number(read('pid')), 0);
      } catch {
        return false;
      }
    }, { timeout: 10_000 }).toBe(false); // PID 1 may take seconds to clear a dead process
    expect(await run('wait', {})).toBe('No background job is running.');
  });

  it('stops waiting, but not the job, when the turn is stopped', async () => {
    await run('bash', { command: 'sleep 60', background: true });
    const controller = new AbortController();
    setTimeout(() => controller.abort(), 100);
    const startedAt = Date.now();
    const result = await run('wait', { timeout: 30 }, { getSignal: () => controller.signal });
    expect(Date.now() - startedAt).toBeLessThan(5000);
    expect(result).toContain('running');
  });

  it('ends its jobs when closed, and rejects an unknown id', async () => {
    await run('bash', { command: 'sleep 60', background: true });
    const [job] = jobs.select('job-1');
    jobs.close();
    await job.finished;
    expect(job.outcome).toBe('signal SIGTERM');
    await expect(run('wait', { job_id: 'job-9' })).rejects.toThrow(/Known: job-1/);
  });
});

describe('todo and ask', () => {
  it('renders the list', async () => {
    expect(
      await run('todo', {
        todos: [
          { content: 'read', status: 'completed' },
          { content: 'write', status: 'in_progress' },
          { content: 'test', status: 'pending' }
        ]
      })
    ).toBe('1/3 completed\n[x] read\n[>] write\n[ ] test');
  });

  it.each<[PermissionVerdict, RegExp]>([
    [{ approved: true, answer: ' pnpm ' }, /^The user answered: pnpm$/],
    [{ approved: true }, /gave no answer/],
    [true, /gave no answer/],
    [false, /dismissed/]
  ])('turns the verdict %j into words', async (verdict, expected) => {
    const gate = vi.fn(async () => verdict);
    const args = { question: 'Which package manager?', options: ['pnpm', 'npm'] };
    expect(await run('ask', args, { getPermissionGate: () => gate })).toMatch(expected);
    expect(gate).toHaveBeenCalledWith(
      { id: 'call-1', name: 'ask', args },
      expect.objectContaining({ reason: 'Which package manager?', riskLevel: 'safe' })
    );
  });

  it('is not offered where nobody can answer', () => {
    expect(createTools({ workspaceDir: dir })).not.toHaveProperty('ask');
  });
});

describe('web_search', () => {
  const exaReply = (text: string, isError = false) =>
    new Response(
      `event: message\ndata: ${JSON.stringify({ jsonrpc: '2.0', id: 1, result: { content: [{ type: 'text', text }], isError } })}\n\n`
    );

  beforeEach(() => {
    vi.stubEnv('EXA_API_KEY', '');
    vi.stubEnv('TAVILY_API_KEY', '');
  });

  it('reads Exa results without a key', async () => {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      exaReply(
        'Title: Vitest\nURL: https://vitest.dev/\nPublished: 2026-01-02\nHighlights:\nFast tests\nin Vite\n\n---\n\nTitle: N/A\nURL: https://example.com/\nText: Other'
      )
    );
    vi.stubGlobal('fetch', fetchMock);
    expect(await run('web_search', { query: 'vitest' })).toBe(
      '1. Vitest (2026-01-02)\nhttps://vitest.dev/\nFast tests\nin Vite\n\n2. https://example.com/\nhttps://example.com/\nOther'
    );
    expect(fetchMock).toHaveBeenCalledOnce();
    expect(fetchMock.mock.calls[0][0]).toBe('https://mcp.exa.ai/mcp');
  });

  it('falls back to the next provider, and names every failure', async () => {
    const tavily = vi.fn(() => Response.json({ results: [{ url: 'https://a.test/', title: 'A', content: 'text' }] }));
    vi.stubGlobal('fetch', async (url: string) => (url.includes('exa') ? exaReply('quota', true) : tavily()));
    expect(await run('web_search', { query: 'x' })).toContain('1. A\nhttps://a.test/');
    tavily.mockImplementation(() => new Response('', { status: 429 }));
    await expect(run('web_search', { query: 'x' })).rejects.toThrow(/Exa: quota; Tavily: HTTP 429/);
  });

  it('starts with the provider that has a key', async () => {
    vi.stubEnv('TAVILY_API_KEY', 'test-key');
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) =>
      Response.json({ results: [{ url: 'https://a.test/', title: 'A' }] })
    );
    vi.stubGlobal('fetch', fetchMock);
    await run('web_search', { query: 'x' });
    expect(fetchMock.mock.calls[0][0]).toBe('https://api.tavily.com/search');
    expect(fetchMock.mock.calls[0][1]?.headers).toMatchObject({ Authorization: 'Bearer test-key' });
  });
});

describe('lsp', () => {
  /** A language server small enough to read. It knows one definition and one mistake. */
  const SERVER = `#!${process.execPath}
let buffer = Buffer.alloc(0);
const docs = new Map();
const send = (m) => { const b = JSON.stringify({ jsonrpc: '2.0', ...m }); process.stdout.write('Content-Length: ' + Buffer.byteLength(b) + '\\r\\n\\r\\n' + b); };
const publish = (uri) => send({ method: 'textDocument/publishDiagnostics', params: { uri, diagnostics: docs.get(uri).includes('bad')
  ? [{ range: { start: { line: 0, character: 6 }, end: { line: 0, character: 9 } }, severity: 1, source: 'ts', code: 2304, message: '坏了' }] : [] } });
const range = { start: { line: 0, character: 6 }, end: { line: 0, character: 9 } };
process.stdin.on('data', (chunk) => {
  buffer = Buffer.concat([buffer, chunk]);
  for (;;) {
    const head = buffer.indexOf('\\r\\n\\r\\n');
    if (head < 0) return;
    const length = Number(/(\\d+)/.exec(buffer.toString('utf8', 0, head))[1]);
    if (buffer.length < head + 4 + length) return;
    const { id, method, params } = JSON.parse(buffer.toString('utf8', head + 4, head + 4 + length));
    buffer = buffer.subarray(head + 4 + length);
    const uri = params?.textDocument?.uri;
    if (method === 'initialize') { send({ id: 99, method: 'workspace/configuration', params: { items: [{}] } }); send({ id, result: { capabilities: {} } }); }
    else if (method === 'textDocument/didOpen') { docs.set(uri, params.textDocument.text); publish(uri); }
    else if (method === 'textDocument/didChange') { docs.set(uri, params.contentChanges[0].text); publish(uri); }
    else if (method === 'textDocument/definition') send({ id, result: params.position.character === 13 ? [{ targetUri: uri, targetSelectionRange: range }] : null });
    else if (method === 'textDocument/references') send({ id, result: [{ uri, range }, { uri, range: { start: { line: 1, character: 13 }, end: { line: 1, character: 16 } } }] });
    else if (method === 'textDocument/hover') send({ id, result: { contents: { kind: 'markdown', value: 'const foo: 1' } } });
    else if (method === 'textDocument/documentSymbol') send({ id, result: [{ name: 'Box', kind: 5, selectionRange: range, children: [{ name: 'open', kind: 6, selectionRange: range }] }] });
    else if (id !== undefined && method) send({ id, error: { code: -32601, message: 'unknown' } });
  }
});`;

  beforeEach(() => {
    write('node_modules/.bin/typescript-language-server', SERVER);
    fs.chmodSync(path.join(dir, 'node_modules/.bin/typescript-language-server'), 0o755);
    write('a.ts', 'const foo = 1;\nconst food = foo;\n');
  });

  it('answers definition, references, hover and symbols', async () => {
    // `foo` is matched as a whole word, not inside `food`.
    const at = { path: 'a.ts', line: 2, symbol: 'foo' };
    expect(await run('lsp', { action: 'definition', ...at })).toBe('a.ts:1: const foo = 1;');
    expect(await run('lsp', { action: 'references', ...at })).toBe('a.ts:1: const foo = 1;\na.ts:2: const food = foo;');
    expect(await run('lsp', { action: 'hover', ...at })).toBe('const foo: 1');
    expect(await run('lsp', { action: 'symbols', path: 'a.ts' })).toBe('1: class Box\n  1: method open');
  });

  it('reports problems from the file as it is on disk now', async () => {
    expect(await run('lsp', { action: 'diagnostics', path: 'a.ts' })).toBe('No problems reported.');
    write('a.ts', 'const bad = 1;\n');
    expect(await run('lsp', { action: 'diagnostics', path: 'a.ts' })).toBe('a.ts:1:7 error: 坏了 (ts 2304)');
  });

  it('explains what is missing', async () => {
    await expect(run('lsp', { action: 'definition', path: 'a.ts' })).rejects.toThrow(/needs line and symbol/);
    await expect(run('lsp', { action: 'hover', path: 'a.ts', line: 1, symbol: 'zzz' })).rejects.toThrow(/not on line 1/);
    vi.stubEnv('PATH', '');
    write('m.go', 'package m\n');
    await expect(run('lsp', { action: 'symbols', path: 'm.go' })).rejects.toThrow(/gopls is not installed/);
    write('x.zzz', '');
    await expect(run('lsp', { action: 'symbols', path: 'x.zzz' })).rejects.toThrow(/No language server is known/);
  });
});

describe('approval rules for the new tools', () => {
  const check = (name: string, args: Record<string, unknown>) =>
    checkRules({ toolCall: { id: '1', name, args }, workspaceDir: '/w' })?.decision ?? null;

  it.each([
    ['grep', { pattern: 'x', path: 'src' }, 'allow'],
    ['grep', { pattern: 'x' }, 'allow'],
    ['glob', { pattern: '*' }, 'allow'],
    ['todo', { todos: [] }, 'allow'],
    ['wait', { job_id: 'job-1', stop: true }, 'allow'],
    ['ask', { question: '?' }, 'allow'],
    ['grep', { pattern: 'x', path: '/etc/shadow' }, 'ask_user'],
    ['web_search', { query: 'x' }, 'ask_user'],
    ['lsp', { action: 'symbols', path: 'a.ts' }, 'ask_user'],
    // An edit is judged like a write, and a background command like any other.
    ['edit_file', { path: 'src/a.ts', edits: [] }, null],
    ['edit_file', { path: '../a.ts', edits: [] }, 'ask_user'],
    ['edit_file', { path: '.git/config', edits: [] }, 'ask_user'],
    ['edit_file', { path: 'a.ts', edits: [], then_run: DENIED_COMMAND }, 'deny'],
    ['bash', { command: DENIED_COMMAND, background: true }, 'deny'],
    ['bash', { command: 'pnpm install', background: true }, 'ask_user']
  ])('%s %j is %s', (name, args, decision) => {
    expect(check(name, args)).toBe(decision);
  });

  it('lets the default automatic approval through, except for denials', async () => {
    const reviewer = new AutoReviewer({ rulesOnly: true, autoApprove: true, workspaceDir: '/w' });
    const decide = async (name: string, args: Record<string, unknown>) =>
      (await reviewer.review({ toolCall: { id: '1', name, args }, workspaceDir: '/w' })).decision;
    expect(await decide('web_search', { query: 'x' })).toBe('allow');
    expect(await decide('edit_file', { path: '../a.ts', edits: [] })).toBe('allow');
    expect(await decide('edit_file', { path: 'a', edits: [], then_run: DENIED_COMMAND })).toBe('deny');
  });

  it('remembers edits by folder', () => {
    const edit = (file: string) => ({ id: '1', name: 'edit_file', args: { path: file } });
    expect(deriveSuggestedPattern(edit('src/x/a.ts'))).toBe('src/x/**');
    expect(matchesPattern('src/x/**', 'edit_file', edit('src/x/b.ts'))).toBe(true);
    expect(matchesPattern('src/x/**', 'edit_file', edit('src/y/b.ts'))).toBe(false);
  });
});

describe('ContextCompactor', () => {
  const turn = (i: number, size: number): ContextMessage => ({
    id: `m${i}`,
    role: 'tool',
    createdAt: i,
    toolResults: [{ toolCallId: `c${i}`, name: 'read_file', result: 'x'.repeat(size) }]
  });
  const kept = (messages: ContextMessage[]) =>
    new ContextCompactor().pruneHistory(messages).filter((m) => String(m.toolResults?.[0].result).length > 300).length;

  it('uses the limit of the tool, not one for all', async () => {
    const compactor = new ContextCompactor({ spilloverDir: path.join(dir, '.spill') });
    const output = 'x'.repeat(10_000);
    expect((await compactor.compactToolResult(output)).spilled).toBe(true);
    expect((await compactor.compactToolResult(output, undefined, 30_000)).text).toBe(output);
  });

  it('trims the oldest output once the total is over budget, in steps', () => {
    const messages = Array.from({ length: 12 }, (_, i) => turn(i, 40_000));
    expect(kept(messages.slice(0, 6))).toBe(6);
    // Over budget: down to half, so that the next turns leave the older ones untouched.
    expect(kept(messages.slice(0, 7))).toBe(5); // the three newest, and the two opening messages
    expect(kept(messages.slice(0, 8))).toBe(6);
    expect(kept([turn(0, 10), turn(1, 10), turn(2, 900_000)])).toBe(1);
  });
});
