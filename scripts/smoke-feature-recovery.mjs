// Run after pnpm build. Kill the actual service, including while its detached checks are alive.
import assert from 'node:assert/strict';
import { execFileSync, fork } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

if (process.send && process.argv[2] === '--fixture-server') {
  const { startServer } = await import('../packages/ui/dist/server.js');
  const server = await startServer({ port: 0, quiet: true, webAuth: false, mcpConfigPath: null, gatewayPath: null });
  process.send(server.url);
} else {
  await verify();
}

async function until(condition, label) {
  const deadline = Date.now() + 10000;
  while (!await condition()) {
    if (Date.now() > deadline) throw new Error(`Timed out waiting for ${label}`);
    await delay(20);
  }
}

async function verify() {
  const home = mkdtempSync(join(tmpdir(), 'superiu-recovery-'));
  const cwd = mkdtempSync(join(home, 'fixture-'));
  const git = (...args) => execFileSync('git', args, {
    cwd, encoding: 'utf8', env: { PATH: process.env.PATH, HOME: home }
  }).trim();
  const state = () => JSON.parse(readFileSync(join(cwd, '.git', 'superiu-feature.json'), 'utf8'));
  const log = join(home, 'checks');
  const checks = () => readFileSync(log, 'utf8').trim().split('\n');
  const calls = [];
  const model = createServer(async (req, res) => {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const { messages } = JSON.parse(raw);
    const { task, requests } = JSON.parse(messages.at(-2).content);
    const key = task?.key ?? requests[0].goal;
    const step = task ? `work ${key}` : `plan ${key}`;
    calls.push(step);
    if (step === 'work cancel') return;
    // Interrupt each selected model step exactly once, before it returns an answer.
    if (['plan grow', 'work next', 'plan grow3'].includes(step) && calls.indexOf(step) === calls.length - 1) return;
    const todos = [{ key, goal: key }];
    if (key === 'grow') todos.push({ key: 'next', goal: 'next', dependsOn: ['grow'] });
    const result = task ? { files: [{ path: `${key}.cjs`, content: 'module.exports = (a, b) => a + b;' }] }
      : { stages: [{ name: key, todos }] };
    const frame = (delta, finish_reason) => 'data: ' + JSON.stringify({ id: 'local', model: 'gpt-4o', created: 1,
      object: 'chat.completion.chunk', choices: [{ index: 0, delta, finish_reason }] }) + '\n\n';
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    res.end(frame({ role: 'assistant', content: JSON.stringify(result) }, null) + frame({}, 'stop') + 'data: [DONE]\n\n');
  });
  model.listen(0, '127.0.0.1');
  await once(model, 'listening');
  let service, url;
  async function boot() {
    service = fork(import.meta.filename, ['--fixture-server'], { cwd, env: {
      PATH: process.env.PATH, HOME: home, TMPDIR: home, OPENAI_API_KEY: 'local-fixture', OPENAI_MODEL_NAME: 'gpt-4o',
      OPENAI_BASE_URL: `http://127.0.0.1:${model.address().port}/v1`, SUPERIU_FEATURE_CHECK: 'node check.cjs'
    } });
    [url] = await once(service, 'message', { signal: AbortSignal.timeout(10000) });
  }
  async function crash() {
    const exit = once(service, 'exit');
    service.kill('SIGKILL');
    assert.deepEqual(await exit, [null, 'SIGKILL']);
    console.log('SIGKILL', service.pid, state().status);
    service = null;
  }
  async function request(command) {
    const response = await fetch(url + '/api/features', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ command, language: 'en' }), signal: AbortSignal.timeout(8000) });
    return { code: response.status, result: await response.json() };
  }
  async function send(command = '/feature', status = 200) {
    const { code, result } = await request(command);
    assert.equal(code, status, JSON.stringify(result));
    return result;
  }
  try {
    git('init', '-q', '-b', 'main');
    git('config', 'user.name', 'Fixture');
    git('config', 'user.email', 'fixture@example.com');
    writeFileSync(join(cwd, 'check.cjs'), `
      const fs = require('node:fs'), assert = require('node:assert/strict');
      const names = fs.readdirSync('.').filter(p => p.endsWith('.cjs') && p !== 'check.cjs').sort();
      for (const name of names) assert.equal(require('./' + name)(-7, 3), -4);
      const log = ${JSON.stringify(log)};
      fs.appendFileSync(log, names.join(',') + '\\n');
      const count = fs.readFileSync(log, 'utf8').trim().split('\\n').length;
      if (count === 2 || count === 4) {
        const timer = setInterval(() => {
          if (fs.existsSync(log + '.release' + count)) { clearInterval(timer); fs.writeFileSync(log + '.finished' + count, 'ok'); }
        }, 20);
        setTimeout(() => process.exit(1), 15000).unref();
      }
    `);
    git('add', '.');
    git('commit', '-qm', 'init');
    await boot();
    const { id } = await send('/feature new grow | first');
    await until(() => calls.includes('plan grow'), 'initial plan');
    await crash();
    await boot();
    await until(() => calls.includes('work next'), 'second task');
    await send(`/feature add ${id} grow2 | second`);
    await crash();
    await boot();
    // No API requests until the persisted state says ready.
    await until(() => state().status === 'ready', 'unattended recovery');
    assert.deepEqual(calls, ['plan grow', 'plan grow', 'work grow', 'work next', 'work next', 'plan grow2', 'work grow2']);
    assert.deepEqual(checks(), ['grow.cjs,grow2.cjs,next.cjs']);
    const completed = calls.length;
    const first = state().card;
    console.log('PASS unattended recovery', id, calls, checks());
    await send(`/feature add ${id} grow3 | third`);
    await until(() => calls.includes('plan grow3'), 'third request');
    await crash();
    git('switch', '-qc', 'unrelated');
    await boot();
    const changed = await send();
    assert.equal(changed.status, 'stuck');
    assert.match(changed.text, /Restore main/);
    const resume = changed.text.match(/\/feature resume \S+ \S+/)[0];
    await send(resume, 409);
    assert.match((await send(`/feature diff ${id}`)).text, /grow2.cjs/);
    git('switch', '-q', 'main');
    await crash();
    await boot();
    assert.equal(state().status, 'stuck');
    assert.equal(calls.length, completed + 1);
    await send(resume);
    await send(resume, 409);
    console.log('PASS branch drift paused, confirmation required even after restoring main');
    await until(() => checks().length === 2, 'detached check');
    await crash();
    await boot();
    const paused = await send();
    assert.equal(paused.status, 'stuck');
    assert.match(paused.text, /Check outcome unknown/);
    assert.match((await send(`/feature diff ${id}`)).text, /grow3.cjs/);
    await send(`/feature approve ${first}`, 409);
    await send(`/feature resume ${id} wrong`, 409);
    const retry = paused.text.match(/\/feature resume \S+ \S+/)[0];
    assert.match((await send(retry, 409)).error, /still running/);
    writeFileSync(log + '.release2', '');
    await until(() => existsSync(log + '.finished2'), 'old check to finish');
    assert.equal(checks().length, 2);
    // The marker can be written a few milliseconds before the process group exits.
    await until(async () => {
      const { code, result } = await request(retry);
      if (code === 200) return true;
      assert.equal(code, 409);
      assert.match(result.error, /still running/);
      return false;
    }, 'old check process group to exit');
    await send(retry, 409);
    await until(() => state().status === 'ready', 'confirmed check');
    assert.deepEqual(calls.slice(completed), ['plan grow3', 'plan grow3', 'work grow3']);
    assert.deepEqual(checks().slice(1), Array(2).fill('grow.cjs,grow2.cjs,grow3.cjs,next.cjs'));
    const second = state().card;
    await crash();
    await boot();
    await send(`/feature approve ${second}`, 409);
    const ready = await send();
    assert.match(ready.text, /A1  first\nA2  second\nA3  third/);
    assert.equal(git('rev-list', '--count', 'HEAD'), '1');
    // Interrupt between Git moving HEAD and the service recording the merge result.
    const hookLog = join(cwd, '.git', 'merge-log');
    writeFileSync(join(cwd, '.git', 'hooks', 'post-merge'), `#!/bin/sh
echo landed >> .git/merge-log
for i in 1 2 3 4 5; do test -f .git/release && break; sleep 1; done
echo stopped >> .git/merge-log
`, { mode: 0o700 });
    const approval = send(`/feature approve ${ready.card}`).catch(err => err);
    await until(() => existsSync(hookLog), 'post-merge hook');
    assert.equal(state().status, 'landing');
    await crash();
    writeFileSync(join(cwd, '.git', 'release'), '');
    await until(() => readFileSync(hookLog, 'utf8').includes('stopped'), 'post-merge exit');
    assert.ok((await approval) instanceof Error);
    await boot();
    assert.equal((await send()).status, 'merged');
    await send(`/feature approve ${ready.card}`, 409);
    assert.equal(readFileSync(hookLog, 'utf8'), 'landed\nstopped\n');
    assert.equal(git('log', '--format=%s'), 'grow\ninit');
    console.log('PASS explicit retry, expired approvals, single squash', calls.slice(completed), checks());
    const cancelled = await send('/feature new cancel');
    await until(() => calls.includes('work cancel'), 'cancellable worker');
    await send(`/feature cancel ${cancelled.id}`);
    const count = calls.length;
    await crash();
    await boot();
    assert.equal((await send()).status, 'cancelled');
    await send(retry, 409);
    assert.equal(calls.length, count);
    assert.equal(checks().length, 3);
    assert.equal(git('for-each-ref', 'refs/worktree'), '');
    console.log('PASS cancelled stays closed, no extra model calls or checks');
    const orphan = await send('/feature new orphan');
    await until(() => checks().length === 4, 'check before cancellation');
    await crash();
    await boot();
    await send(`/feature cancel ${orphan.id}`);
    await crash();
    await boot();
    assert.match((await send('/feature new blocked', 409)).error, /still running/);
    assert.equal(checks().length, 4);
    assert.deepEqual(calls.slice(count), ['plan orphan', 'work orphan']);
    writeFileSync(log + '.release4', '');
    await until(() => existsSync(log + '.finished4'), 'cancelled check to finish');
    console.log('PASS neither retry nor cancel and restart can overlap a surviving check');
  } finally {
    if (service && service.exitCode === null && !service.signalCode) {
      service.kill('SIGKILL');
      await once(service, 'exit');
    }
    model.closeAllConnections();
    model.close();
    rmSync(home, { recursive: true, force: true });
  }
}
