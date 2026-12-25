import { spawn } from 'node:child_process';
import * as fs from 'node:fs/promises';
import * as path from 'node:path';
import { createInterface } from 'node:readline';
import * as vm from 'node:vm';
import { tool } from 'ai';
import { execa } from 'execa';
import { z } from 'zod';
import { referencesSensitivePath } from '../review/rules.js';
import { withResultLimit } from '../spillover.js';
import { intent, requireLocal, type FsToolOptions } from './shared.js';

const MAX_SEARCH_CHARS = 30_000;
const MAX_LINE_CHARS = 500;
const MAX_FILE_BYTES = 2_000_000;
const MAX_WALKED_FILES = 50_000;
/** One file may hold up the event loop this long before the pattern is given up on. */
const REGEX_TIMEOUT_MS = 1000;

/** `*`, `?`, `**`, `{a,b}` and `[abc]`. Without a slash the pattern matches names at any depth. */
export function globToRegExp(glob: string): RegExp {
  const pattern = glob
    .replace(/^(?:\.\/)+/, '')
    .replace(/\/$/, '/**')
    .replace(/(?:\*\*\/)+/g, '**/');
  let source = '';
  let depth = 0;
  for (let i = 0; i < pattern.length; i++) {
    const char = pattern[i];
    if (char === '*' && pattern[i + 1] === '*') {
      i++;
      if (pattern[i + 1] === '/') {
        i++;
        source += '(?:[^/]+/)*';
      } else source += '.*';
    } else if (char === '*') source += '[^/]*';
    else if (char === '?') source += '[^/]';
    else if (char === '{') {
      depth++;
      source += '(?:';
    } else if (char === '}' && depth) {
      depth--;
      source += ')';
    } else if (char === ',' && depth) source += '|';
    else if (char === '[' && pattern.indexOf(']', i + 2) > 0) {
      const end = pattern.indexOf(']', i + 2);
      source += `[${pattern.slice(i + 1, end).replace(/\\/g, '\\\\').replace(/^!/, '^')}]`;
      i = end;
    } else source += char.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }
  if (depth) throw new Error(`Unbalanced { in glob '${glob}'`);
  return new RegExp(`^${pattern.includes('/') ? '' : '(?:.*/)?'}${source}$`);
}

/** Files under `root`, relative to it with `/`. Ignored files are left out where git can tell. */
async function listFiles(root: string, signal?: AbortSignal): Promise<string[]> {
  const git = await execa('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard'], {
    cwd: root,
    reject: false,
    cancelSignal: signal
  });
  // Nothing listed also means that `root` itself is ignored, such as a build folder.
  if (git.exitCode === 0 && git.stdout) return [...new Set(git.stdout.split('\0'))].filter(Boolean);

  const files: string[] = [];
  const pending = [''];
  while (pending.length && files.length < MAX_WALKED_FILES) {
    signal?.throwIfAborted();
    const dir = pending.shift()!;
    const entries = await fs.readdir(path.join(root, dir), { withFileTypes: true }).catch(() => []);
    for (const entry of entries) {
      const file = dir ? `${dir}/${entry.name}` : entry.name;
      if (entry.isFile()) files.push(file);
      else if (entry.isDirectory() && entry.name !== '.git' && entry.name !== 'node_modules') pending.push(file);
    }
  }
  return files;
}

interface SearchOptions {
  /** Folder that is searched, or that holds the one file. */
  root: string;
  /** The one file to search, by name. Everything under `root` when absent. */
  file?: string;
  pattern: string;
  literal?: boolean;
  ignoreCase?: boolean;
  context: number;
  signal?: AbortSignal;
}

interface Row {
  file: string;
  line: number;
  text: string;
  match: boolean;
}

/** Search with ripgrep. Resolves `false` when it is not installed. `onRow` returns false to stop. */
async function ripgrep(search: SearchOptions, onRow: (row: Row) => boolean): Promise<boolean> {
  const args = ['--no-config', '--json', '--hidden', '--sort=path', '--glob=!.git'];
  if (search.ignoreCase) args.push('--ignore-case');
  if (search.literal) args.push('--fixed-strings');
  if (search.context) args.push(`--context=${search.context}`);
  const child = spawn('rg', [...args, `--regexp=${search.pattern}`, '--', search.file ?? '.'], {
    cwd: search.root,
    stdio: ['ignore', 'pipe', 'pipe'],
    signal: search.signal
  });
  let failure: NodeJS.ErrnoException | undefined;
  let stderr = '';
  let stopped = false;
  const closed = new Promise<number | null>((resolve) => {
    child.once('error', (err) => (failure = err));
    child.once('close', resolve);
  });
  child.stderr.on('data', (chunk) => (stderr += chunk));

  const decode = (data: { text?: string; bytes?: string }) =>
    data.text ?? Buffer.from(data.bytes ?? '', 'base64').toString('utf-8');
  for await (const line of createInterface({ input: child.stdout })) {
    if (stopped) continue;
    const { type, data } = JSON.parse(line);
    if (type !== 'match' && type !== 'context') continue;
    stopped = !onRow({
      file: decode(data.path).replace(/\\/g, '/').replace(/^\.\//, ''),
      line: data.line_number,
      text: decode(data.lines),
      match: type === 'match'
    });
    if (stopped) child.kill();
  }

  const code = await closed;
  search.signal?.throwIfAborted();
  if (failure?.code === 'ENOENT') return false;
  if (failure) throw failure;
  // 1 means no match. With 2, some files could not be read; that only matters when nothing was found.
  if (!stopped && code !== 0 && code !== 1) throw new Error(stderr.trim() || `rg exited with code ${code}`);
  return true;
}

/** The same search in JavaScript, for machines without ripgrep. */
async function scan(search: SearchOptions, onRow: (row: Row) => boolean): Promise<void> {
  const source = search.literal
    ? search.pattern.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    : search.pattern;
  const sandbox = vm.createContext({
    regex: new RegExp(source, search.ignoreCase ? 'i' : ''),
    lines: [] as string[]
  });
  // A pattern can backtrack for hours. Only a vm timeout can interrupt a running match.
  const script = new vm.Script('lines.flatMap((line, i) => regex.test(line) ? [i] : [])');

  const files = search.file ? [search.file] : (await listFiles(search.root, search.signal)).sort();
  for (const file of files) {
    search.signal?.throwIfAborted();
    const absolute = path.join(search.root, file);
    const stat = await fs.stat(absolute).catch(() => null);
    if (!stat?.isFile() || (stat.size > MAX_FILE_BYTES && !search.file)) continue;
    const content = await fs.readFile(absolute, 'utf-8').catch(() => '\0');
    if (content.includes('\0')) continue;

    const lines = content.split(/\r?\n/);
    if (lines.at(-1) === '') lines.pop(); // the end of the last line, not a line of its own
    sandbox.lines = lines;
    let hits: number[];
    try {
      hits = script.runInContext(sandbox, { timeout: REGEX_TIMEOUT_MS });
    } catch {
      throw new Error(`The pattern took too long on ${file}. Simplify it, or set literal.`);
    }
    const matched = new Set(hits);
    let next = 0;
    for (const hit of hits) {
      const last = Math.min(lines.length - 1, hit + search.context);
      for (let i = Math.max(next, hit - search.context); i <= last; i++) {
        if (!onRow({ file, line: i + 1, text: lines[i], match: matched.has(i) })) return;
      }
      next = last + 1;
    }
  }
}

/** Resolve the folder or file a search starts from. */
async function searchTarget(options: FsToolOptions, name: string, target = '.') {
  const context = requireLocal(options, name);
  const absolute = context.resolvePath(target);
  const stat = await fs.stat(absolute);
  const root = stat.isDirectory() ? absolute : path.dirname(absolute);
  return {
    root,
    file: stat.isDirectory() ? undefined : path.basename(absolute),
    /** Path to show: relative to the workspace, so that it can be handed to read_file as is. */
    display(file: string) {
      const full = path.join(root, file);
      const relative = path.relative(context.workspaceDir, full);
      return (relative.startsWith('..') || path.isAbsolute(relative) ? full : relative).replace(/\\/g, '/');
    }
  };
}

const readable = (root: string, file: string) => !referencesSensitivePath(path.join(root, file));

export function createGrepTool(options: FsToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Search file contents by regular expression. Returns path:line:text. Skips files ignored by git.',
      parameters: z.object({
        description: intent,
        pattern: z.string().min(1).describe('Regular expression, matched line by line'),
        path: z.string().optional().describe('Folder or file to search (default: the workspace)'),
        glob: z
          .string()
          .optional()
          .describe('Only files matching this glob, relative to path, e.g. "*.ts" or "src/**/*.{ts,tsx}"'),
        ignore_case: z.boolean().optional(),
        literal: z.boolean().optional().describe('Treat pattern as plain text'),
        context: z.number().int().min(0).max(20).optional().describe('Lines to show around each match'),
        limit: z.number().int().min(1).max(1000).optional().describe('Maximum matches (default: 100)')
      }),
      execute: async ({ pattern, path: target, glob, ignore_case, literal, context = 0, limit = 100 }) => {
        const { root, file, display } = await searchTarget(options, 'grep', target);
        const filter = glob ? globToRegExp(glob) : undefined;
        const search: SearchOptions = {
          root,
          file,
          pattern,
          literal,
          ignoreCase: ignore_case,
          context,
          signal: options.getSignal?.()
        };

        const rows: string[] = [];
        let matches = 0;
        let size = 0;
        let notice = '';
        let last: { file: string; line: number } | undefined;
        const onRow = (row: Row): boolean => {
          if (filter && !filter.test(row.file)) return true;
          if (!readable(root, row.file)) return true;
          if (row.match && matches === limit) {
            notice = `[Stopped at ${limit} matches. Raise limit or narrow the pattern.]`;
            return false;
          }
          // Once full, only what follows the last match is still wanted.
          if (!row.match && matches === limit && (last?.file !== row.file || row.line !== last.line + 1)) return true;
          const text = row.text.replace(/\r?\n$/, '');
          const mark = row.match ? ':' : '-';
          const line =
            `${display(row.file)}${mark}${row.line}${mark}` +
            (text.length > MAX_LINE_CHARS ? `${text.slice(0, MAX_LINE_CHARS)}…` : text);
          if (size + line.length > MAX_SEARCH_CHARS) {
            notice = '[Output limit reached. Narrow the pattern, path or glob.]';
            return false;
          }
          if (context && last && (last.file !== row.file || row.line !== last.line + 1)) rows.push('--');
          rows.push(line);
          size += line.length + 1;
          if (row.match) matches++;
          last = row;
          return true;
        };

        if (!(await ripgrep(search, onRow))) await scan(search, onRow);
        if (!matches) return 'No matches found.';
        return notice ? `${rows.join('\n')}\n${notice}` : rows.join('\n');
      }
    }),
    MAX_SEARCH_CHARS * 2
  );
}

export function createGlobTool(options: FsToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Find files by name, most recently changed first. Skips files ignored by git.',
      parameters: z.object({
        description: intent,
        pattern: z
          .string()
          .min(1)
          .describe('Glob relative to path, e.g. "src/**/*.ts". Without a slash, e.g. "*.ts", it matches at any depth.'),
        path: z.string().optional().describe('Folder to search (default: the workspace)'),
        limit: z.number().int().min(1).max(1000).optional().describe('Maximum files (default: 200)')
      }),
      execute: async ({ pattern, path: target, limit = 200 }) => {
        const { root, file: single, display } = await searchTarget(options, 'glob', target);
        if (single) throw new Error(`${target} is a file, not a folder.`);
        const relative = path.isAbsolute(pattern) ? path.relative(root, pattern).replace(/\\/g, '/') : pattern;
        const matcher = globToRegExp(relative);
        const names = (await listFiles(root, options.getSignal?.())).filter((name) => matcher.test(name));

        const found: { name: string; time: number }[] = [];
        for (let i = 0; i < names.length; i += 200) {
          const batch = names.slice(i, i + 200).map(async (name) => {
            const stat = await fs.stat(path.join(root, name)).catch(() => null);
            // git also lists deleted files and submodule folders.
            if (stat?.isFile()) found.push({ name, time: stat.mtimeMs });
          });
          await Promise.all(batch);
        }
        if (!found.length) return 'No files found.';
        found.sort((a, b) => b.time - a.time || a.name.localeCompare(b.name));
        const shown = found.slice(0, limit).map(({ name }) => display(name));
        if (found.length > limit) shown.push(`[${limit} of ${found.length} files. Raise limit or narrow the pattern.]`);
        return shown.join('\n');
      }
    }),
    MAX_SEARCH_CHARS * 2
  );
}
