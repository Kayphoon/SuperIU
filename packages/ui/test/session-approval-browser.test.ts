import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { AiSdkStepAdapter } from '@agent/core';
import { startServer, type ServerHandle } from '../src/server.js';

// Run with SUPERIU_TEST_PLAYWRIGHT set to the Playwright entry point (e.g. /path/to/playwright/index.mjs).
// Playwright can use its bundled browser or SUPERIU_TEST_CHROMIUM as an executable override.
const playwright = process.env.SUPERIU_TEST_PLAYWRIGHT;
const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAACklEQVR4nGMAAQAABQABDQottAAAAABJRU5ErkJggg==', 'base64');

describe.skipIf(!playwright)('Session drafts and tool approvals in the browser', () => {
  let browser: any;
  let page: any;
  let server: ServerHandle;
  let workspace: string;

  beforeAll(async () => {
    const { chromium } = await import(playwright!);
    browser = await chromium.launch({ executablePath: process.env.SUPERIU_TEST_CHROMIUM });
  });

  afterAll(async () => {
    await browser?.close();
  });

  beforeEach(async () => {
    workspace = mkdtempSync(join(tmpdir(), 'superiu-browser-'));
    vi.stubEnv('SUPERIU_AUTO_REVIEW', '1');
    vi.stubEnv('SUPERIU_AUTO_APPROVE', '0');
    server = await startServer({
      host: '127.0.0.1', port: 0, workspaceDir: workspace, quiet: true,
      webAuth: false, gatewayPath: null, mcpConfigPath: null
    });
    page = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: 'reduce' });
    page.setDefaultTimeout(4_000);
    await page.route(/^https?:\/\//, (route: any) => {
      if (new URL(route.request().url()).origin === server.url) return route.continue();
      if (route.request().url() === 'https://cdn.tailwindcss.com/') {
        return route.fulfill({ contentType: 'application/javascript', body: 'window.tailwind = {};' });
      }
      return route.abort();
    });
  });

  afterEach(async () => {
    await page?.close();
    await server?.close();
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    rmSync(workspace, { recursive: true, force: true });
  });

  const api = (path: string, body?: object) => fetch(`${server.url}/api/${path}`, body && {
    method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body)
  });

  async function loadSession(sessionIdOrPath: string) {
    const response = await api('sessions/load', { sessionIdOrPath });
    expect(response.status).toBe(200);
    return (await response.json()).status.sessionId as string;
  }

  const prompt = () => page.locator('#prompt');
  const transcript = () => page.locator('#transcript');
  const sendButton = () => page.locator('#btn-send');
  const poll = <T>(read: () => Promise<T>) => expect.poll(read, { timeout: 4_000 });

  async function openPage() {
    const failures: string[] = [];
    page.on('response', (response: { url(): string; status(): number; ok(): boolean }) => {
      const url = new URL(response.url());
      if (url.origin === server.url && url.pathname.endsWith('.js') && !response.ok()) {
        failures.push(`${response.status()} ${url.pathname}`);
      }
    });
    page.on('pageerror', (error: Error) => failures.push(error.message));
    const settings = page.waitForResponse(`${server.url}/api/settings`).catch(() => null);
    expect((await page.goto(server.url)).status()).toBe(200);
    expect(failures, 'The page failed to load a script').toEqual([]);
    expect((await settings)?.status(), failures.join('\n')).toBe(200);
  }

  it('restores only the active session’s text and images after switches and a stale send', async () => {
    vi.spyOn(AiSdkStepAdapter.prototype, 'callStep').mockResolvedValue({ text: 'Acknowledged.', toolCalls: [] });
    const main = await loadSession('main');
    expect(await (await api('chat', { prompt: 'Main history' })).text()).toContain('"type":"done"');
    const task = (await (await api('sessions/new', {})).json()).status.sessionId as string;
    expect(task).not.toBe(main);
    expect(await (await api('chat', { prompt: 'Task history' })).text()).toContain('"type":"done"');
    await openPage();

    const attach = (name: string) => page.locator('#composer-file-input').setInputFiles({
      name, mimeType: 'image/png', buffer: pixel
    });
    const expectDraft = async (text: string, images: string[]) => {
      await poll(() => prompt().inputValue()).toBe(text);
      await poll(() => page.locator('#composer-attachments img').evaluateAll(
        (nodes: HTMLImageElement[]) => nodes.map(node => node.alt)
      )).toEqual(images);
    };
    const switchTo = async (id: string, ownHistory: string, otherHistory: string) => {
      const mainButton = page.locator('#btn-main-session');
      if (id === main) {
        await mainButton.click();
      } else {
        const sidebarToggle = page.locator('#btn-toggle-sidebar');
        if (await sidebarToggle.getAttribute('aria-expanded') === 'false') await sidebarToggle.click();
        await page.locator('#session-list li').filter({ hasText: id.slice(0, 8) }).click();
      }
      await transcript().getByText(ownHistory, { exact: true }).waitFor();
      expect(await mainButton.getAttribute('aria-pressed')).toBe(String(id === main));
      expect(await transcript().getByText(otherHistory, { exact: true }).count()).toBe(0);
    };

    await transcript().getByText('Task history', { exact: true }).waitFor();
    await prompt().fill('Unsent task text');
    await attach('task.png');
    await expectDraft('Unsent task text', ['task.png']);

    // A second client changes the active server session while this page still shows the task.
    await loadSession('main');
    const stale = page.waitForResponse(`${server.url}/api/chat`);
    await sendButton().click();
    expect((await stale).status()).toBe(409);
    await sendButton().waitFor();
    await expectDraft('Unsent task text', ['task.png']);
    expect(await transcript().getByText('Unsent task text', { exact: true }).count()).toBe(0);
    const mainMessages = await (await api('messages')).json();
    expect(mainMessages.filter((message: { role: string }) => message.role === 'user'))
      .toMatchObject([{ content: 'Main history' }]);

    await switchTo(main, 'Main history', 'Task history');
    await expectDraft('', []);
    // An attachment-only draft must be saved too.
    await attach('main.png');
    await expectDraft('', ['main.png']);
    await switchTo(task, 'Task history', 'Main history');
    await expectDraft('Unsent task text', ['task.png']);
    await switchTo(main, 'Main history', 'Task history');
    await expectDraft('', ['main.png']);
    await prompt().fill('Unsent main text');
    await switchTo(task, 'Task history', 'Main history');
    await expectDraft('Unsent task text', ['task.png']);

    const sent = page.waitForResponse(`${server.url}/api/chat`);
    await sendButton().click();
    const response = await sent;
    expect(response.status()).toBe(200);
    expect(response.request().postDataJSON()).toMatchObject({
      expectedSessionId: task, prompt: 'Unsent task text', attachments: [{ name: 'task.png' }]
    });
    await sendButton().waitFor();
    await switchTo(main, 'Main history', 'Unsent task text');
    await expectDraft('Unsent main text', ['main.png']);
    await switchTo(task, 'Unsent task text', 'Main history');
    await expectDraft('', []);
  });

  it.each([
    { action: 'approve', state: 'approved', writes: true },
    { action: 'approve-session', state: 'approved', writes: true },
    { action: 'reject', state: 'rejected', writes: false },
    { action: 'stop', state: 'stale', writes: false }
  ])('transitions a pending tool approval to $state via $action', async ({ action, state, writes }) => {
    const filename = 'approval-result.txt';
    const result = join(workspace, filename);
    const toolCallId = `approval-${action}`;
    const reason = 'Confirm the file write';
    vi.spyOn(AiSdkStepAdapter.prototype, 'callStep').mockImplementation(async ({ tools, messages }) => {
      if (!tools) {
        return { text: JSON.stringify({ decision: 'ask_user', riskLevel: 'medium', reason }), toolCalls: [] };
      }
      if (messages.at(-1)?.role === 'user') {
        return { text: '', toolCalls: [{ id: toolCallId, name: 'write_file', args: { path: filename, content: 'confirmed' } }] };
      }
      return { text: 'Turn complete.', toolCalls: [] };
    });

    await loadSession('main');
    await openPage();
    await prompt().fill('Write the fixture file');
    await sendButton().click();
    const card = transcript().locator('.siu-approval');
    const decisions = card.locator('button');
    const notice = page.locator('#agents-notice');
    await card.locator('.siu-btn-reject').waitFor();
    await notice.waitFor();
    expect(await card.getAttribute('data-state')).toBe('pending');
    expect(await decisions.count()).toBe(3);
    expect(await card.locator('button:enabled').count()).toBe(3);
    expect(existsSync(result)).toBe(false);

    const agentsTab = page.locator('#workspace-nav [data-view="agents"]');
    const agents = page.locator('#agents-view');
    const openApproval = agents.locator('.ag-banner [data-act="open-approval"]');
    if (action === 'approve') {
      const originalCard = await card.elementHandle();
      await agentsTab.click();
      await agents.getByText(reason, { exact: false }).first().waitFor();
      expect(await originalCard.isVisible()).toBe(false);
      await openApproval.click();
      expect(await page.locator('#workspace-nav [data-view="chat"]').getAttribute('aria-current')).toBe('page');
      expect(await originalCard.isVisible()).toBe(true);
      expect(await originalCard.getAttribute('data-state')).toBe('pending');
      expect(existsSync(result)).toBe(false);
    }

    if (action === 'stop') {
      const stopped = page.waitForResponse((reply: { url(): string }) => new URL(reply.url()).pathname === '/api/abort');
      await page.locator('#btn-abort').click();
      expect((await stopped).status()).toBe(200);
    } else {
      const decision = page.waitForResponse(`${server.url}/api/approve`);
      await card.locator(`.siu-btn-${action}`).click();
      const response = await decision;
      expect(response.status()).toBe(200);
      expect(await response.json()).toEqual({
        ok: true, toolCallId, approved: writes, ...(action === 'approve-session' ? { remember: 'session' } : {})
      });
    }
    await poll(() => card.getAttribute('data-state')).toBe(state);
    await sendButton().waitFor();
    await notice.waitFor({ state: 'hidden' });
    expect(await card.locator('button:enabled').count()).toBe(0);
    expect(await decisions.count()).toBe(action === 'stop' ? 0 : 3);

    // Once a turn is settled, an old decision cannot execute or repeat its tool call.
    expect((await api('approve', { toolCallId, approved: true })).status).toBe(404);
    expect(existsSync(result)).toBe(writes);
    if (writes) expect(readFileSync(result, 'utf8')).toBe('confirmed');
    if (action === 'approve') {
      await agentsTab.click();
      expect(await openApproval.count()).toBe(0);
    }
  });
});
