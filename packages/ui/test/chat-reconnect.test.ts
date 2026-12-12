/**
 * Seamless-reconnection tests for `POST /api/chat` and `GET /api/chat/stream`.
 *
 * A real ephemeral server is driven over HTTP with a parked `AgentRunner.run`,
 * so the SSE framing, the per-turn journal, the grace window and the reattach
 * replay are all exercised end to end rather than through mocks of the seams
 * under test.
 */

import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { AgentRunner, type RunnerCallbacks } from '@agent/core';
import { startServer, type ServerHandle } from '../src/server.js';

interface SseFrame {
  type: string;
  seqId?: number;
  [key: string]: unknown;
}

/** Parse a `fetch` SSE body, handing each `data:` frame to `onFrame`. */
async function readSse(
  response: Response,
  onFrame: (frame: SseFrame) => boolean | void
): Promise<void> {
  const reader = response.body?.getReader();
  if (!reader) return;
  const decoder = new TextDecoder();
  let buffer = '';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let sep: number;
      while ((sep = buffer.indexOf('\n\n')) !== -1) {
        const block = buffer.slice(0, sep);
        buffer = buffer.slice(sep + 2);
        const dataLine = block.split('\n').find((line) => line.startsWith('data: '));
        if (!dataLine) continue;
        const frame = JSON.parse(dataLine.slice('data: '.length)) as SseFrame;
        if (onFrame(frame) === true) {
          await reader.cancel().catch(() => undefined);
          return;
        }
      }
    }
  } catch {
    // The client aborted mid-read: the disconnect under test, not a failure.
  }
}

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

describe('Seamless reconnection (chat turn journal)', () => {
  let handle: ServerHandle | undefined;
  let workspace: string;

  beforeEach(() => {
    workspace = fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-chat-reconnect-'));
  });

  afterEach(async () => {
    vi.unstubAllEnvs();
    if (handle) {
      const closing = handle;
      handle = undefined;
      await closing.close();
    }
    vi.restoreAllMocks();
    vi.useRealTimers();
    fs.rmSync(workspace, { recursive: true, force: true });
  });

  async function boot(chatGraceMs?: number): Promise<void> {
    handle = await startServer({
      port: 0,
      host: '127.0.0.1',
      workspaceDir: workspace,
      quiet: true,
      webAuth: false,
      gatewayPath: null,
      mcpConfigPath: null,
      chatGraceMs
    });
  }

  /** Park the next `run()` so the turn stays in flight until `release()`. */
  function parkRun(): {
    captured: () => RunnerCallbacks;
    release: (text?: string) => void;
    instance: () => AgentRunner;
  } {
    let callbacks: RunnerCallbacks | undefined;
    let release!: (text?: string) => void;
    const spy = vi.spyOn(AgentRunner.prototype, 'run').mockImplementation(
      (_prompt: string, cbs?: RunnerCallbacks) =>
        new Promise<string>((resolve) => {
          callbacks = cbs;
          release = (text = 'final') => resolve(text);
        })
    );
    return {
      captured: () => callbacks!,
      release: (text?: string) => release(text),
      instance: () => spy.mock.instances[0] as AgentRunner
    };
  }

  async function status(): Promise<{ activeTurn: { turnId: string; lastSeqId: number } | null }> {
    const response = await fetch(`${handle!.url}/api/status`);
    return (await response.json()) as { activeTurn: { turnId: string; lastSeqId: number } | null };
  }

  async function startChat(signal?: AbortSignal): Promise<Response> {
    return fetch(`${handle!.url}/api/chat`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ prompt: 'hello' }),
      signal
    });
  }

  it('only delivers a browser action to the originating POST, and accepts its reply once', async () => {
    const spy = vi.spyOn(AgentRunner.prototype, 'run').mockImplementation(async (_, __, options) =>
      options?.browser ? options.browser({ action: 'click', ref: 'control-2' }) : 'no browser');
    await boot(10_000);
    const post = (route: string, body: object) => fetch(`${handle!.url}/api/${route}`, {
      method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body)
    });
    const { browserContext } = await (await fetch(`${handle!.url}/api/status`)).json();
    const chat = await post('chat', { prompt: 'click', browserContext });
    const frames: SseFrame[] = [];
    const reading = readSse(chat, frame => { frames.push(frame); });
    await vi.waitFor(() => expect(frames[0]?.type).toBe('browser'));
    const reply = { id: frames[0].id, result: 'clicked once' };
    expect((await post('browser/result', reply)).status).toBe(400);
    expect((await post('browser/claim', { id: 'wrong' })).status).toBe(400);
    expect((await post('browser/claim', { id: reply.id })).status).toBe(200);
    expect((await post('browser/claim', { id: reply.id })).status).toBe(409);
    expect((await post('browser/result', { ...reply, id: 'wrong' })).status).toBe(400);
    expect((await post('browser/result', reply)).status).toBe(200);
    await reading;
    expect(frames.at(-1)).toMatchObject({ type: 'done', finalText: 'clicked once', seqId: 1 });
    expect((await post('browser/claim', { id: reply.id })).status).toBe(400);
    expect((await post('browser/result', reply)).status).toBe(400);
    const replay = await fetch(`${handle!.url}/api/chat/stream?fromSeqId=0`);
    expect(await replay.text()).not.toContain(String(reply.id));
    expect(await (await startChat()).text()).toContain('no browser');
    expect(spy).toHaveBeenCalledTimes(2);
  });

  it('rejects a shared preview send after another client switches away and back', async () => {
    await boot(10_000);
    const post = (route: string, body: object) => fetch(`${handle!.url}/api/${route}`, {
      method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body)
    });
    const loadMain = async () => (await (await post('sessions/load', { sessionIdOrPath: 'main' })).json()).status;
    const first = await loadMain();
    expect((await post('sessions/new', {})).status).toBe(200);
    const reopened = await loadMain();
    expect(reopened.sessionId).toBe(first.sessionId);
    expect(reopened.browserContext).not.toBe(first.browserContext);
    expect((await post('chat', {
      prompt: 'stale click', expectedSessionId: first.sessionId, browserContext: first.browserContext
    })).status).toBe(409);
    expect(await (await fetch(`${handle!.url}/api/messages`)).json()).toEqual([]);
  });

  it('stamps strictly increasing seqId from 1 and reports the active turn', async () => {
    const parked = parkRun();
    await boot(10_000);

    const chat = await startChat();
    expect(chat.status).toBe(200);
    await vi.waitFor(() => expect(parked.captured()).toBeDefined());

    const frames: SseFrame[] = [];
    let resolveDone!: () => void;
    const done = new Promise<void>((resolve) => {
      resolveDone = resolve;
    });
    const reading = readSse(chat, (frame) => {
      frames.push(frame);
      if (frame.type === 'done') {
        resolveDone();
        return true;
      }
    });

    const callbacks = parked.captured();
    callbacks.onStatusChange?.('running');
    callbacks.onChunk?.('a');
    callbacks.onChunk?.('b');

    await vi.waitFor(() => expect(frames.length).toBe(3));
    expect(frames.map((f) => f.seqId)).toEqual([1, 2, 3]);

    // While the turn is in flight the status carries the live journal head.
    const running = await status();
    expect(running.activeTurn).not.toBeNull();
    expect(running.activeTurn!.lastSeqId).toBe(3);
    expect(typeof running.activeTurn!.turnId).toBe('string');

    parked.release('final');
    await done;
    await reading;

    expect(frames.map((f) => f.seqId)).toEqual([1, 2, 3, 4]);
    expect(frames.map((f) => f.type)).toEqual(['status', 'chunk', 'chunk', 'done']);

    // Terminal: idle again, even though the journal is retained for catch-up.
    expect((await status()).activeTurn).toBeNull();
  });

  it('keeps the turn running and the journal intact when the socket drops', async () => {
    const parked = parkRun();
    const abortSpy = vi.spyOn(AgentRunner.prototype, 'abort');
    await boot(10_000);

    const controller = new AbortController();
    const chat = await startChat(controller.signal);
    await vi.waitFor(() => expect(parked.captured()).toBeDefined());

    const seen: SseFrame[] = [];
    const reading = readSse(chat, (frame) => {
      seen.push(frame);
    });

    parked.captured().onChunk?.('one');
    parked.captured().onChunk?.('two');
    await vi.waitFor(() => expect(seen.length).toBe(2));

    controller.abort();
    await reading;
    // Let the server observe the close before asserting.
    await sleep(50);

    // The turn is NOT aborted immediately, and its frames are still journaled.
    expect(abortSpy).not.toHaveBeenCalled();
    const running = await status();
    expect(running.activeTurn).not.toBeNull();
    expect(running.activeTurn!.lastSeqId).toBe(2);

    // Settle so the grace timer cannot outlive the test.
    parked.release('final');
    await vi.waitFor(async () => expect((await status()).activeTurn).toBeNull());
  });

  it('replays exactly the missed frames on reattach and continues to terminal', async () => {
    const parked = parkRun();
    await boot(10_000);

    const controller = new AbortController();
    const chat = await startChat(controller.signal);
    await vi.waitFor(() => expect(parked.captured()).toBeDefined());

    const seen: SseFrame[] = [];
    const reading = readSse(chat, (frame) => {
      seen.push(frame);
    });

    parked.captured().onStatusChange?.('running'); // seqId 1
    parked.captured().onChunk?.('one'); // seqId 2
    parked.captured().onChunk?.('two'); // seqId 3
    await vi.waitFor(() => expect(seen.length).toBe(3));

    controller.abort();
    await reading;

    // Frames produced while nobody is attached are journaled, not delivered.
    parked.captured().onChunk?.('three'); // seqId 4
    parked.captured().onChunk?.('four'); // seqId 5

    const stream = await fetch(`${handle!.url}/api/chat/stream?fromSeqId=2`);
    expect(stream.status).toBe(200);
    expect(stream.headers.get('content-type')).toContain('text/event-stream');

    const replayed: SseFrame[] = [];
    let resolveDone!: () => void;
    const done = new Promise<void>((resolve) => {
      resolveDone = resolve;
    });
    const streamReading = readSse(stream, (frame) => {
      replayed.push(frame);
      if (frame.type === 'done') {
        resolveDone();
        return true;
      }
    });

    // A live frame after reattach, then the terminal frame.
    parked.captured().onChunk?.('five'); // seqId 6
    parked.release('final'); // seqId 7

    await done;
    await streamReading;

    // Exactly the frames after 2, in order: no duplicates, no gaps.
    expect(replayed.map((f) => f.seqId)).toEqual([3, 4, 5, 6, 7]);
    expect(replayed.map((f) => f.type)).toEqual(['chunk', 'chunk', 'chunk', 'chunk', 'done']);
  });

  it('aborts the turn when no client reattaches before the grace window', async () => {
    const parked = parkRun();
    const abortSpy = vi.spyOn(AgentRunner.prototype, 'abort');
    await boot(80);

    const controller = new AbortController();
    const chat = await startChat(controller.signal);
    await vi.waitFor(() => expect(parked.captured()).toBeDefined());

    const reading = readSse(chat, () => undefined);
    parked.captured().onChunk?.('x');
    controller.abort();
    await reading;

    await vi.waitFor(() => expect(abortSpy).toHaveBeenCalledTimes(1), { timeout: 3_000 });

    // Settle the parked run so nothing leaks into the next test.
    parked.release('final');
    await vi.waitFor(async () => expect((await status()).activeTurn).toBeNull());
  });

  it.each(['sessions/new', 'sessions/load', 'sessions/delete', 'clear'])('retires the terminal replay after %s', async (route) => {
    vi.spyOn(AgentRunner.prototype, 'run').mockImplementation(async function (this: AgentRunner, prompt) {
      this.session.appendMessage({ role: 'user', content: prompt });
      return 'previous answer';
    });
    await boot();
    const chat = await startChat();
    const id = chat.headers.get('X-SuperIU-Turn-Id');
    const { sessionId } = await (await fetch(`${handle!.url}/api/status`)).json();
    await chat.text();
    const stream = `${handle!.url}/api/chat/stream`;
    expect(await (await fetch(`${stream}?turnId=${id}`)).text()).toContain('previous answer');
    const body = JSON.stringify({ sessionIdOrPath: route === 'sessions/load' ? 'main' : sessionId });
    expect((await fetch(`${handle!.url}/api/${route}`, { method: 'POST', body })).status).toBe(200);
    const stale = await fetch(`${stream}?turnId=${id}`);
    expect(await stale.text()).not.toContain('previous answer');
    expect(stale.status).toBe(409);
    expect(await (await fetch(stream)).text()).toBe('data: {"type":"sync","activeTurn":null}\n\n');
  });

  it('keeps the original cursor gap visible when an offline phone misses over 2000 frames', async () => {
    const parked = parkRun();
    await boot();
    const chat = await startChat();
    await chat.body!.cancel();
    for (let i = 1; i <= 2001; i++) parked.captured().onChunk?.(String(i));
    parked.release();
    const replay = await fetch(`${handle!.url}/api/chat/stream?fromSeqId=0`);
    const frames: SseFrame[] = [];
    await readSse(replay, frame => { frames.push(frame); });
    expect(frames).toHaveLength(2000);
    expect(frames[0]).toMatchObject({ seqId: 3, text: '3' });
    expect(frames.at(-1)).toMatchObject({ seqId: 2002, type: 'done' });
  });

  // Wait for the server's close handler before advancing time. HTTP stays real.
  function watchGrace() {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const timers = vi.spyOn(globalThis, 'setTimeout');
    return async (response: Response, onFrame?: (frame: SseFrame) => void) => {
      timers.mockClear();
      if (onFrame) await readSse(response, frame => { onFrame(frame); return true; });
      else await response.body!.cancel();
      await vi.waitFor(() => expect(timers.mock.calls.some(([, ms]) => Number(ms) >= 90_000)).toBe(true));
    };
  }

  it.each([undefined, '0', '86401'])('uses the 90s fallback for grace setting %s', async (value) => {
    vi.stubEnv('SUPERIU_CHAT_GRACE_SECONDS', value);
    const parked = parkRun();
    const abort = vi.spyOn(AgentRunner.prototype, 'abort');
    await boot();
    const chat = await startChat();
    const disconnect = watchGrace();
    await disconnect(chat);
    vi.advanceTimersByTime(89_000);
    expect(abort).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1_001);
    expect(abort).toHaveBeenCalledTimes(1);
    parked.release();
    expect((await status()).activeTurn).toBeNull();
  });

  it('cancels immediately and only once while a detached run winds down', async () => {
    const parked = parkRun();
    const abort = vi.spyOn(AgentRunner.prototype, 'abort');
    await boot(90_000);
    const chat = await startChat();
    const disconnect = watchGrace();
    await disconnect(chat);
    const session = parked.instance().getSessionId();
    const response = await fetch(`${handle!.url}/api/abort?expectedSessionId=${session}`, { method: 'POST' });
    expect(response.status).toBe(200);
    expect(abort).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(90_001);
    parked.release();
    expect(abort).toHaveBeenCalledTimes(1);
  });

  it('lets a phone resume beyond 90s twice with one run and a bounded offline window', async () => {
    vi.stubEnv('SUPERIU_CHAT_GRACE_SECONDS', '21600');
    const parked = parkRun();
    const abort = vi.spyOn(AgentRunner.prototype, 'abort');
    await boot();
    const desktop = await startChat();
    const id = desktop.headers.get('X-SuperIU-Turn-Id');
    const disconnect = watchGrace();
    await disconnect(desktop);
    vi.advanceTimersByTime(90_001);
    expect(abort).not.toHaveBeenCalled();
    parked.captured().onChunk?.('offline');
    expect((await status()).activeTurn).toEqual({ turnId: id, lastSeqId: 1 });
    expect((await startChat()).status).toBe(409);
    const stream = `${handle!.url}/api/chat/stream?turnId=${id}&fromSeqId=`;
    const phone = await fetch(stream + '0');
    vi.advanceTimersByTime(21_600_000);
    expect(abort).not.toHaveBeenCalled();
    const frames: SseFrame[] = [];
    await disconnect(phone, frame => frames.push(frame));
    parked.captured().onChunk?.('again');
    const back = await fetch(stream + '1');
    await disconnect(back);
    vi.advanceTimersByTime(21_599_000);
    expect(abort).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1_001);
    expect(abort).toHaveBeenCalledTimes(1);
    parked.release('stopped');
    await readSse(await fetch(stream + '1'), frame => { frames.push(frame); });
    expect(frames).toMatchObject([
      { seqId: 1, text: 'offline' }, { seqId: 2, text: 'again' }, { seqId: 3, type: 'done' }
    ]);
    expect(await (await fetch(stream + '3')).text()).toBe('');
    expect(AgentRunner.prototype.run).toHaveBeenCalledTimes(1);
  });

  it('keeps both clients attached and rejects stale session and turn requests', async () => {
    const parked = parkRun();
    await boot(100);
    const post = (path: string, body: object) => fetch(`${handle!.url}/api/${path}`, {
      method: 'POST', body: JSON.stringify(body)
    });
    expect((await post('chat', { prompt: 'hello', expectedSessionId: 'stale' })).status).toBe(409);
    const desktop = await startChat();
    const { activeTurn } = await status();
    expect(desktop.headers.get('X-SuperIU-Turn-Id')).toBe(activeTurn!.turnId);
    expect((await post('abort?expectedSessionId=other', {})).status).toBe(409);
    expect((await post('clear', {})).status).toBe(409);
    expect((await post('sessions/delete', { id: parked.instance().getSessionId() })).status).toBe(409);
    expect((await post('sessions/new', {})).status).toBe(409);
    expect((await post('sessions/load', { sessionIdOrPath: 'other' })).status).toBe(409);
    expect((await fetch(`${handle!.url}/api/chat/stream?turnId=other`)).status).toBe(409);
    parked.captured().onChunk?.('first');
    const mobile = await fetch(`${handle!.url}/api/chat/stream?turnId=${activeTurn!.turnId}`);
    parked.captured().onChunk?.('second');
    parked.release();
    const [left, right] = await Promise.all([desktop.text(), mobile.text()]);
    expect(left).toContain('second');
    expect(left).toContain('"done"');
    expect(right).toEqual(left);
  });

  it('keeps a permanent main conversation apart from ordinary tasks across restarts', async () => {
    const api = async (path: string, body?: object) => {
      const response = await fetch(`${handle!.url}/api/${path}`, body && { method: 'POST', body: JSON.stringify(body) });
      expect(response.status).toBe(200);
      return response.json() as Promise<{ status: { sessionId: string; isMain: boolean }; messages: unknown[] }>;
    };
    await boot(1_000);
    const main = await api('sessions/main');
    expect(main.status.isMain).toBe(true);
    expect(main.messages).toEqual([]);
    await handle!.close();
    await boot(1_000);
    const id = main.status.sessionId;
    expect((await api('sessions/main')).status.sessionId).toBe(id);
    const loaded = await api('sessions/load', { sessionIdOrPath: 'main' });
    expect(loaded.status).toMatchObject({ sessionId: id, isMain: true });
    vi.spyOn(AgentRunner.prototype, 'run').mockImplementation(async function (this: AgentRunner, prompt) {
      this.session.appendMessage({ role: 'user', content: prompt });
      return 'done';
    });
    await (await startChat()).text();
    const task = await api('sessions/new', {});
    expect(task.status.isMain).toBe(false);
    expect((await fetch(`${handle!.url}/api/messages?expectedSessionId=${id}`)).status).toBe(409);
    expect(await api(`messages?expectedSessionId=${task.status.sessionId}`)).toEqual([]);
    expect(task.status.sessionId).not.toBe(id);
    expect(task.messages).toEqual([]);
    const chat = await fetch(`${handle!.url}/api/chat`, { method: 'POST', body: JSON.stringify({ prompt: 'separate' }) });
    await chat.text();
    await handle!.close();
    await boot(1_000);
    expect(await api('sessions/main')).toMatchObject({
      status: { sessionId: id, isMain: true }, messages: [{ content: 'hello' }]
    });
    const reopened = await api('sessions/load', { sessionIdOrPath: task.status.sessionId });
    expect(reopened.messages).toMatchObject([{ content: 'separate' }]);
    expect((await api('sessions/load', { sessionIdOrPath: 'main' })).messages).toMatchObject([{ content: 'hello' }]);
  });

  it('opens main without taking over an unrelated live task', async () => {
    const parked = parkRun();
    await boot(1_000);
    const chat = await startChat();
    const task = parked.instance().getSessionId();
    const live = await status();
    const snapshot = await (await fetch(`${handle!.url}/api/sessions/main`)).json();
    expect(snapshot).toMatchObject({ status: { isMain: true, activeTurn: null, status: 'busy' }, messages: [] });
    expect(parked.instance().getSessionId()).toBe(task);
    expect((await status()).activeTurn).toEqual(live.activeTurn);
    parked.release();
    await chat.text();
  });

  it('answers a stream request with a sync frame when no turn is active', async () => {
    await boot(1_000);

    const response = await fetch(`${handle!.url}/api/chat/stream?fromSeqId=0`);
    expect(response.status).toBe(200);
    expect(response.headers.get('content-type')).toContain('text/event-stream');
    expect(await response.text()).toBe('data: {"type":"sync","activeTurn":null}\n\n');
  });
});
