import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { AiSdkStepAdapter, FeatureEngine, type StepCallParams } from '@agent/core';
import { startServer, type ServerHandle } from '../src/server.js';

let cwd: string;
let server: ServerHandle;
const git = (...args: string[]) => execFileSync('git', args, { cwd, encoding: 'utf8' }).trim();
const boot = () => startServer({ port: 0, workspaceDir: cwd, quiet: true, gatewayPath: null, mcpConfigPath: null, webAuth: false });
const reply = (data: object) => ({ text: JSON.stringify(data), toolCalls: [] });
const stage = (goal: string) => ({ name: goal, todos: [{ key: goal, goal }] });
const file = (name: string, content = 'module.exports = (a,b) => a+b') => reply({ files: [{ path: name, content }] });
const brief = ({ messages }: StepCallParams) => JSON.parse(String(messages.at(-2)!.content));

async function send(command = '/feature', status = 200) {
  const res = await fetch(`${server.url}/api/features`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ command, language: 'en' })
  });
  const body = await res.json() as { id: string; status: string; text: string; card: string };
  expect(res.status, JSON.stringify(body)).toBe(status);
  return body;
}

async function waitFor(status: string) {
  return vi.waitFor(async () => {
    const result = await send();
    expect(result.status, result.text).toBe(status);
    return result;
  }, { timeout: 5000, interval: 30 });
}

beforeEach(async () => {
  cwd = mkdtempSync(join(tmpdir(), 'superiu-feature-'));
  git('init', '-q', '-b', 'main');
  git('config', 'user.name', 'Fixture');
  git('config', 'user.email', 'fixture@example.com');
  writeFileSync(join(cwd, 'sum.test.js'), `for (const name of require('fs').readdirSync('.').filter(f => f.endsWith('.cjs'))) {
    require('node:assert').equal(require('./'+name)(2,3), 5);
  }`);
  git('add', '.');
  git('commit', '-qm', 'init');
  vi.stubEnv('SUPERIU_FEATURE_CHECK', 'node --test');
  server = await boot();
});

afterEach(async () => {
  await server.close();
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  rmSync(cwd, { recursive: true, force: true });
});

it('grow keeps the same Lead history, invalidates old cards and lands one tested squash across clients', async () => {
  let release!: () => void;
  const parked = new Promise<void>(resolve => { release = resolve; });
  const rounds: number[] = [];
  const steps: string[] = [];
  vi.spyOn(AiSdkStepAdapter.prototype, 'callStep').mockImplementation(async params => {
    const { task, requests } = brief(params);
    if (!task) {
      rounds.push(params.messages.filter(m => m.role === 'assistant').length);
      steps.push('plan ' + requests[0].goal);
      return reply({ stages: [stage(requests[0].goal)] });
    }
    if (task.goal === 'grow') await parked;
    steps.push(task.goal);
    return file(task.goal + '.cjs');
  });
  const base = git('rev-parse', 'HEAD');
  writeFileSync(join(cwd, 'notes.local'), 'untouched');
  const session = async () => (await (await fetch(`${server.url}/api/status`)).json() as { sessionId: string }).sessionId;
  const original = await session();
  const { id } = await send('/feature new grow | first');
  const running = await waitFor('running');
  expect(running).toMatchObject({
    id, activeStage: 0, runningKeys: ['grow'], requests: [{ goal: 'grow', acceptance: ['first'] }],
    stages: [{ todos: [{ key: 'grow', dependsOn: [] }], done: [] }]
  });
  expect(running).not.toHaveProperty('checkpoint');
  expect(running).not.toHaveProperty('leadHistory');
  expect(server.isIdle()).toBe(false);
  await send(`/feature add ${id} grow2 | second`);
  expect(steps).toEqual(['plan grow']);
  release();
  const first = await waitFor('ready');
  expect(first).toMatchObject({ runningKeys: [], checks: { ok: true }, stat: expect.stringContaining('grow2.cjs') });
  expect(await send(`/feature diff ${id}`)).toMatchObject({ id, card: first.card, head: expect.stringMatching(/^[0-9a-f]{40}$/) });
  expect(steps).toEqual(['plan grow', 'grow', 'plan grow2', 'grow2']);
  await send(`/feature add ${id} grow3 | third`);
  await send(`/feature approve ${first.card}`, 409);
  const second = await waitFor('ready');
  expect(second.text).toMatch(/A1  first\nA2  second\nA3  third/);
  expect(rounds).toEqual([0, 1, 2]);
  expect(git('rev-parse', 'HEAD')).toBe(base);
  expect(await session()).toBe(original);
  await server.close();
  server = await boot();
  const restored = await send();
  expect(restored.card).not.toBe(second.card);
  await send(`/feature approve ${first.card}`, 409);
  await send(`/feature approve ${second.card}`, 409);
  expect((await send(`/feature approve ${restored.card}`)).status).toBe('merged');
  await send(`/feature approve ${restored.card}`, 409);
  await send(`/feature cancel ${id}`, 409);
  expect(git('log', '--format=%s')).toBe('grow\ninit');
  expect(git('ls-files', '*.cjs').split('\n')).toEqual(['grow.cjs', 'grow2.cjs', 'grow3.cjs']);
  expect(readFileSync(join(cwd, 'notes.local'), 'utf8')).toBe('untouched');
  expect(git('worktree', 'list').split('\n')).toHaveLength(1);
});

it('runs independent work together, honours dependency and stage boundaries, and returns failed checks and rejection to the Lead', async () => {
  let release!: () => void;
  const parked = new Promise<void>(resolve => { release = resolve; });
  const steps: string[] = [];
  const feedback: string[] = [];
  vi.spyOn(AiSdkStepAdapter.prototype, 'callStep').mockImplementation(async params => {
    const { task, repair } = brief(params);
    if (repair) {
      feedback.push(repair);
      return reply({ stages: [stage(feedback.length === 1 ? 'fix' : 'docs')] });
    }
    if (!task) return reply({ stages: [{ name: 'functions', todos: [
      { key: 'a', goal: 'a' }, { key: 'b', goal: 'b', dependsOn: ['a'] }, { key: 'c', goal: 'c' }
    ] }, stage('last')] });
    steps.push(task.key);
    if (task.key === 'a') { await parked; return file('a.cjs', 'module.exports = (a,b) => a-b'); }
    if (task.key === 'fix') return file('a.cjs');
    if (task.key === 'docs') return file('notes.md', 'addition');
    return file(task.key + '.cjs');
  });
  await send('/feature new calc');
  await waitFor('running');
  expect(steps).toEqual(['a', 'c']);
  release();
  const card = (await waitFor('ready')).card;
  expect(steps).toEqual(['a', 'c', 'b', 'last', 'fix']);
  expect(feedback[0]).toContain('Checks failed');
  await send(`/feature reject ${card}`, 409);
  await send(`/feature reject ${card} add docs`);
  const next = await waitFor('ready');
  expect(feedback[1]).toBe('add docs');
  expect((await send(`/feature diff ${next.id}`)).text).toContain('notes.md');
  git('commit', '-qm', 'unrelated', '--allow-empty');
  await send(`/feature approve ${next.card}`, 409);
  await send(`/feature cancel ${next.id}`);
  expect(git('log', '--format=%s')).toBe('unrelated\ninit');
});

it('returns read-only findings to the Lead before replacing pending stages and dispatching workers', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep');
  spy.mockResolvedValueOnce(reply({ stages: [{ ...stage('inspect'), kind: 'explore' }, stage('obsolete')] }))
    .mockResolvedValueOnce(reply({ read: ['sum.test.js'] }))
    .mockResolvedValueOnce(reply({ findings: 'Only .cjs files are checked', files: [{ path: 'ignored', content: 'ignored' }] }))
    .mockResolvedValueOnce(reply({ stages: [stage('implement')] }))
    .mockResolvedValueOnce(file('sum.cjs'));
  const { id } = await send('/feature new add');
  const ready = await waitFor('ready');
  expect(spy.mock.calls[2][0].messages.at(-1)?.content).toContain('readdirSync');
  expect(brief(spy.mock.calls[3][0]).progress[0].findings).toEqual(['Only .cjs files are checked']);
  expect(brief(spy.mock.calls[4][0]).findings).toEqual(['Only .cjs files are checked']);
  expect(ready.text).not.toContain('obsolete');
  expect((await send(`/feature diff ${id}`)).text).not.toContain('ignored');
  await send(`/feature cancel ${id}`);
});

it('cancels a busy worker without disturbing the conversation or accepting a late result', async () => {
  vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [stage('wait')] }))
    .mockImplementationOnce(({ signal }) => new Promise(resolve => {
      signal!.addEventListener('abort', () => resolve(file('late.cjs')));
    }));
  const { id } = await send('/feature new wait');
  await waitFor('running');
  await send('/feature new duplicate', 409);
  await send('/feature add other wrong', 409);
  expect((await send(`/feature cancel ${id}`)).status).toBe('cancelled');
  expect(server.isIdle()).toBe(true);
  expect(git('for-each-ref', 'refs/worktree')).toBe('');
  expect(git('log', '--format=%s')).toBe('init');
});

it('accepts only the first cancellation while a worker is winding down', async () => {
  let stopped!: () => void;
  const abort = new Promise<void>(resolve => { stopped = resolve; });
  const caller = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [stage('wait')] }))
    .mockImplementationOnce(async ({ signal }) => {
      signal!.addEventListener('abort', stopped);
      await abort;
      await new Promise(resolve => setTimeout(resolve, 250));
      return file('late.cjs');
    });
  const { id } = await send('/feature new wait');
  await waitFor('running');
  const command = `/feature cancel ${id}`;
  const first = send(command);
  await abort;
  await send(command, 409);
  expect((await first).status).toBe('cancelled');
  expect(caller).toHaveBeenCalledTimes(2);
  expect(git('for-each-ref', 'refs/worktree')).toBe('');
});

it('resumes only the unfinished task before planning queued additions, without waiting for a client', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [{ name: 'both', todos: [
      { key: 'first', goal: 'first' }, { key: 'later', goal: 'later', dependsOn: ['first'] }
    ] }] }))
    .mockResolvedValueOnce(file('first.cjs'))
    .mockImplementationOnce(({ signal }) => new Promise((_, reject) => {
      signal!.addEventListener('abort', () => reject(signal!.reason));
    }))
    .mockResolvedValueOnce(file('later.cjs'))
    .mockResolvedValueOnce(reply({ stages: [stage('extra')] }))
    .mockResolvedValueOnce(file('extra.cjs'));
  const { id } = await send('/feature new interrupt');
  await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(3));
  await send(`/feature add ${id} extra`);
  await server.close();
  server = await boot();
  await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(6));
  const calls = spy.mock.calls.map(([p]) => brief(p));
  expect(calls.map(c => c.task?.key ?? 'plan')).toEqual(['plan', 'first', 'later', 'later', 'plan', 'extra']);
  expect(calls[3].requests).toEqual(calls[2].requests);
  expect(calls[4].requests[0].goal).toBe('extra');
  await waitFor('ready');
  expect((await send(`/feature diff ${id}`)).text).toContain('first.cjs');
  await send(`/feature cancel ${id}`);
  await server.close();
  server = await boot();
  expect((await send()).status).toBe('cancelled');
  expect(spy).toHaveBeenCalledTimes(6);
  expect(git('log', '--format=%s')).toBe('init');
});

it('retains a rejection and the Lead history across an interrupted planning round', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [stage('first')] }))
    .mockResolvedValueOnce(file('first.cjs'))
    .mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce(reply({ stages: [stage('docs')] }))
    .mockResolvedValueOnce(file('notes.md', 'usage'));
  const { id } = await send('/feature new add');
  const card = (await waitFor('ready')).card;
  await send(`/feature reject ${card} add usage`);
  await server.close();
  vi.stubEnv('SUPERIU_FEATURE_CHECK', '');
  server = await boot();
  await send('/feature', 403);
  expect(spy).toHaveBeenCalledTimes(3);
  await server.close();
  vi.stubEnv('SUPERIU_FEATURE_CHECK', 'node --test');
  server = await boot();
  await waitFor('ready');
  expect(spy.mock.calls[3][0].messages).toEqual(spy.mock.calls[2][0].messages);
  expect(brief(spy.mock.calls[3][0]).repair).toBe('add usage');
  await send(`/feature approve ${card}`, 409);
  await send(`/feature cancel ${id}`);
});

it('blocks a second owner and requires a matching checkout, candidate and check command to resume', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [stage('first'), stage('later')] }))
    .mockResolvedValueOnce(file('src/first.cjs'))
    .mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce(file('later.cjs'));
  const { id } = await send('/feature new drift');
  await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(3));
  expect(() => new FeatureEngine(cwd, { callStep: spy }, 'node --test')).toThrow(/locked/);
  await server.close();
  const ref = 'refs/worktree/superiu-feature';
  const saved = git('rev-parse', ref);
  git('update-ref', ref, 'HEAD');
  server = await boot();
  const paused = await send();
  expect(paused.status).toBe('stuck');
  expect(paused.text).toContain('Candidate changed');
  expect((await send(`/feature diff ${id}`)).text).toContain('first.cjs');
  const resume = paused.text.match(/\/feature resume \S+ \S+/)![0];
  await send(resume, 409);
  git('update-ref', ref, saved);
  writeFileSync(join(cwd, 'sum.test.js'), 'local');
  await send(resume, 409);
  git('restore', 'sum.test.js');
  writeFileSync(join(cwd, 'src'), 'user file');
  await send(resume, 409);
  expect(readFileSync(join(cwd, 'src'), 'utf8')).toBe('user file');
  rmSync(join(cwd, 'src'));
  mkdirSync(join(cwd, 'src'));
  writeFileSync(join(cwd, 'src/first.cjs'), 'untracked');
  await send(resume, 409);
  rmSync(join(cwd, 'src/first.cjs'));
  writeFileSync(join(cwd, 'src/other.cjs'), 'unrelated');
  await server.close();
  vi.stubEnv('SUPERIU_FEATURE_CHECK', 'node --version');
  server = await boot();
  await send(resume, 409);
  await server.close();
  vi.stubEnv('SUPERIU_FEATURE_CHECK', 'node --test');
  server = await boot();
  expect(spy).toHaveBeenCalledTimes(3);
  await send(resume);
  await send(resume, 409);
  await waitFor('ready');
  expect(spy).toHaveBeenCalledTimes(4);
  await send(`/feature cancel ${id}`);
});

it('requires host opt-in, filters the check environment and cancels a running check', async () => {
  await server.close();
  vi.stubEnv('SUPERIU_FEATURE_CHECK', '');
  server = await boot();
  await send('/feature new disabled', 403);
  vi.stubEnv('FEATURE_TEST_SECRET', 'host only');
  vi.stubEnv('SUPERIU_FEATURE_CHECK', 'node check.cjs');
  const marker = join(cwd, 'started');
  vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [stage('check')] }))
    .mockResolvedValueOnce(file('check.cjs', `
      require('node:fs').writeFileSync(${JSON.stringify(marker)}, process.env.FEATURE_TEST_SECRET || 'filtered');
      setInterval(() => {}, 1000);
    `));
  const { id } = await send('/feature new check');
  await vi.waitFor(() => expect(readFileSync(marker, 'utf8')).toBe('filtered'), { timeout: 3000 });
  expect((await send()).status).toBe('verifying');
  expect((await send(`/feature cancel ${id}`)).status).toBe('cancelled');
  expect(git('worktree', 'list').split('\n')).toHaveLength(1);
  expect(git('for-each-ref', 'refs/worktree')).toBe('');
});

it('limits fan-out to three and refills a slot before the slowest task finishes', async () => {
  const started: string[] = [];
  const finish = new Map<string, () => void>();
  vi.spyOn(AiSdkStepAdapter.prototype, 'callStep').mockImplementation(async params => {
    const { task } = brief(params);
    if (!task) return reply({ stages: [{ name: 'batch', todos: ['a','b','c','d'].map(key => ({ key, goal: key })) }] });
    started.push(task.key);
    await new Promise<void>(resolve => finish.set(task.key, resolve));
    return file(`${task.key}.cjs`);
  });
  const { id } = await send('/feature new batch');
  await waitFor('running');
  expect(started).toEqual(['a', 'b', 'c']);
  finish.get('b')!();
  await vi.waitFor(() => expect(started).toEqual(['a','b','c','d']));
  for (const release of finish.values()) release();
  const { card } = await waitFor('ready');
  writeFileSync(join(cwd, 'a.cjs'), 'local');
  await send(`/feature approve ${card}`, 409);
  expect(readFileSync(join(cwd, 'a.cjs'), 'utf8')).toBe('local');
  await send(`/feature cancel ${id}`);
});

it('does not let a restarted parallel worker overwrite a completed sibling', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep')
    .mockResolvedValueOnce(reply({ stages: [{ name: 'parallel', todos: [
      { key: 'a', goal: 'a' }, { key: 'b', goal: 'b' }
    ] }] }))
    .mockResolvedValueOnce(file('same.md', 'saved'))
    .mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce(file('same.md', 'replacement'));
  const { id } = await send('/feature new parallel');
  await vi.waitFor(async () => expect((await send()).text).toContain('1/2'));
  await server.close();
  server = await boot();
  expect((await waitFor('stuck')).text).toContain('overlapping');
  expect((await send(`/feature diff ${id}`)).text).toContain('+saved');
  expect(spy).toHaveBeenCalledTimes(4);
  await send(`/feature cancel ${id}`);
});

it('fails closed for cycles, escaped paths and overlapping workers', async () => {
  const spy = vi.spyOn(AiSdkStepAdapter.prototype, 'callStep');
  for (const [path, error] of [['cycle', 'Dependency cycle'], ['../escape', 'Unsafe'], ['same', 'overlapping']]) {
    spy.mockImplementation(async p => brief(p).task ? file(path) : reply({ stages: [{ name: 'bad', todos: [
      { key: 'a', goal: 'first', dependsOn: path === 'cycle' ? ['b'] : [] },
      { key: 'b', goal: 'second', dependsOn: path === 'cycle' ? ['a'] : [] }
    ] }] }));
    const { id } = await send('/feature new test');
    expect((await waitFor('stuck')).text).toContain(error);
    await send(`/feature cancel ${id}`);
  }
  expect(git('log', '--format=%s')).toBe('init');
});
