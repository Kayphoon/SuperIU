import { execFile, execFileSync } from 'node:child_process';
import { lstatSync, mkdtempSync, realpathSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { LocalExecutionContext } from '../execution/local.js';

const run = promisify(execFile);

function allowed(file: string): boolean {
  return !/[\\\x00-\x1f:]/.test(file) && file.split('/').every(segment =>
    segment && !/^(?:\.{1,2}|\.git|\.superiu|\.env.*)$/i.test(segment));
}

/** Build candidates in a private Git index. Model output never names a host file to write. */
export class FeatureRepository {
  readonly stateFile: string;
  readonly ref: string;

  constructor(private readonly cwd: string) {
    if (realpathSync(cwd) !== this.git('rev-parse', '--show-toplevel').trimEnd()) {
      throw new Error('Open the Git repository root to run a feature.');
    }
    this.stateFile = join(this.git('rev-parse', '--absolute-git-dir').trimEnd(), 'superiu-feature.json');
    // Worktree-local refs allow two checkouts of the same repository to run independently.
    this.ref = 'refs/worktree/superiu-feature';
  }

  private git(...args: string[]) {
    return execFileSync('git', args, { cwd: this.cwd, encoding: 'utf8', stdio: 'pipe', maxBuffer: 8 << 20 });
  }

  target() {
    const branch = this.git('branch', '--show-current').trim();
    if (!branch) throw new Error('Check out a local branch before starting a feature.');
    return { branch, base: this.git('rev-parse', 'HEAD').trim() };
  }

  private candidateRef() {
    return this.git('for-each-ref', '--format=%(objectname)', this.ref).trim();
  }

  confirmWorktree(base: string, head: string) {
    if (this.git('status', '--porcelain', '--untracked-files=no')) {
      throw new Error('Tracked files changed. Review and restore them before continuing.');
    }
    const additions = this.git('diff', '--no-renames', '--diff-filter=A', '--name-only', '-z', base, head, '--');
    if (additions) {
      const paths = additions.split('\0').filter(Boolean);
      // A pathspec for src/a does not match an untracked file named src.
      for (const path of paths) {
        for (let i = path.indexOf('/'); i !== -1; i = path.indexOf('/', i + 1)) {
          const parent = path.slice(0, i);
          const entry = lstatSync(join(this.cwd, parent), { throwIfNoEntry: false });
          if (!entry) break;
          if (!entry.isDirectory()) throw new Error(`Untracked file overlaps the candidate: ${parent}`);
        }
      }
      const conflict = this.git('--literal-pathspecs', 'ls-files', '--others', '-z', '--', ...paths).split('\0')[0];
      if (conflict) throw new Error(`Untracked file overlaps the candidate: ${conflict}`);
    }
  }

  confirm(branch: string, base: string, head: string) {
    const target = this.target();
    if (target.branch !== branch || target.base !== base) {
      throw new Error(`Restore ${branch} at ${base} before continuing.`);
    }
    const actual = this.candidateRef();
    if (actual !== (base === head ? '' : head)) {
      throw new Error(`Candidate changed. Review ${this.ref} (${actual || 'missing'}) and saved ${head}.`);
    }
    if (head !== base && this.git('rev-parse', `${head}^`).trim() !== base) {
      throw new Error('Candidate has a different parent.');
    }
  }

  list(head: string) {
    return this.git('ls-tree', '-rz', '--name-only', head).split('\0').filter(allowed).join('\n').slice(0, 24000);
  }

  read(head: string, file: string) {
    if (!allowed(file)) throw new Error('Invalid repository path');
    const object = `${head}:${file}`;
    if (this.git('cat-file', '-t', object).trim() !== 'blob' || Number(this.git('cat-file', '-s', object)) > 64000) {
      throw new Error('Only small files can be read');
    }
    return this.git('cat-file', 'blob', object);
  }

  candidate(base: string, head: string, snapshot: string, title: string, edits: { path: string; content: string }[]) {
    const dir = mkdtempSync(join(tmpdir(), 'superiu-index-'));
    const index = (args: string[], input?: string) => execFileSync('git', args, {
      cwd: this.cwd, encoding: 'utf8', input, stdio: 'pipe',
      env: { ...process.env, GIT_INDEX_FILE: join(dir, 'index') }
    }).trim();
    try {
      index(['read-tree', head]);
      // Another worker may have finished since this one read its snapshot.
      const seen = new Set(snapshot === head ? [] : this.git('diff', '--no-renames', '--name-only', '-z', snapshot, head).split('\0'));
      for (const { path, content } of edits) {
        if (!allowed(path) || seen.has(path)) throw new Error(`Unsafe or overlapping edit: ${path}`);
        seen.add(path);
        const entry = index(['--literal-pathspecs', 'ls-files', '-s', '--', path]);
        if (entry && !/^100(644|755) /.test(entry)) throw new Error(`Not a regular file: ${path}`);
        const blob = index(['hash-object', '-w', '--stdin'], content);
        index(['update-index', '--add', '--cacheinfo', entry.slice(0, 6) || '100644', blob, path]);
      }
      const tree = index(['write-tree']);
      if (tree === index(['rev-parse', `${head}^{tree}`])) throw new Error('No changes from workers');
      // Every revision is a squash candidate with the original base as its sole parent.
      const name = index(['config', '--default', 'SuperIU', '--get', 'user.name']);
      const email = index(['config', '--default', 'superiu@localhost', '--get', 'user.email']);
      const sha = index(['-c', `user.name=${name}`, '-c', `user.email=${email}`, 'commit-tree', tree, '-p', base, '-m', title]);
      this.git('update-ref', this.ref, sha, head === base ? '' : head);
      return sha;
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }

  async check(head: string, command: string, signal: AbortSignal, beforeRun: (dir: string, pid: number) => void) {
    const dir = mkdtempSync(join(tmpdir(), 'superiu-check-'));
    try {
      await run('git', ['worktree', 'add', '--detach', dir, head], { cwd: this.cwd });
      try {
        signal.throwIfAborted();
        // Checks run code from the candidate. Only the host can opt in and choose the command.
        const context = new LocalExecutionContext({ workspaceDir: dir });
        const result = await context.executeCommand({
          command, signal, timeoutMs: 300000,
          onSpawn: pid => beforeRun(dir, pid),
          env: { PATH: process.env.PATH ?? '', HOME: dir, CI: '1' }
        });
        signal.throwIfAborted();
        const ok = result.exitCode === 0 && !result.timedOut;
        const output = result.timedOut ? 'Check timed out' : `${result.stdout}\n${result.stderr}`.trim();
        return { ok, output: output.slice(-2000) };
      } finally {
        await run('git', ['worktree', 'remove', '--force', dir], { cwd: this.cwd });
      }
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }

  diff(base: string, head: string, stat = false) {
    return this.git('diff', '--no-ext-diff', '--no-textconv', stat ? '--stat' : '--patch', base, head, '--').trimEnd();
  }

  land(branch: string, base: string, head: string) {
    this.confirm(branch, base, head);
    this.git('merge', '--ff-only', '--no-overwrite-ignore', head);
  }

  release(head: string) {
    if (this.candidateRef() === head) this.git('update-ref', '-d', this.ref, head);
  }
}
