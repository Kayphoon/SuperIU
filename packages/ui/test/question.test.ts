import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { PiStepAdapter } from '@agent/core';
import { startServer, type ServerHandle } from '../src/server.js';

let server: ServerHandle;
let workspace: string;

beforeEach(async () => {
  workspace = mkdtempSync(join(tmpdir(), 'superiu-question-'));
  vi.stubEnv('SUPERIU_AUTO_REVIEW', '1');
  // Automatic approval is the default, and must not answer a question for the user.
  vi.stubEnv('SUPERIU_AUTO_APPROVE', '1');
  server = await startServer({
    host: '127.0.0.1', port: 0, workspaceDir: workspace, quiet: true,
    webAuth: false, gatewayPath: null, mcpConfigPath: null
  });
});

afterEach(async () => {
  await server.close();
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  rmSync(workspace, { recursive: true, force: true });
});

const post = (path: string, body: object) => fetch(`${server.url}/api/${path}`, {
  method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body)
});

/** Start a turn in which the model asks, reply once the question arrives, and return what the model was told. */
async function ask(reply: object) {
  let told: unknown;
  vi.spyOn(PiStepAdapter.prototype, 'callStep').mockImplementation(async ({ tools, messages }) => {
    if (!tools) return { text: 'A title', toolCalls: [] };
    const last = messages.at(-1);
    if (last?.role === 'user') {
      return {
        text: '',
        toolCalls: [{ id: 'ask-1', name: 'ask', args: { question: 'Which one?', options: ['pnpm', 'npm'] } }]
      };
    }
    told = (last?.content as unknown as { result: unknown }[])[0].result;
    return { text: 'Done.', toolCalls: [] };
  });

  const response = await post('chat', { prompt: 'Go' });
  const decoder = new TextDecoder();
  let stream = '';
  let approve: Response | undefined;
  for await (const chunk of response.body!) {
    stream += decoder.decode(chunk, { stream: true });
    if (!approve && stream.includes('approval_request')) {
      approve = await post('approve', { toolCallId: 'ask-1', ...reply });
    }
  }
  return { told, stream, status: approve?.status };
}

it('passes the answer the user typed or picked to the model', async () => {
  const { told, stream, status } = await ask({ approved: true, answer: 'pnpm' });
  expect(status).toBe(200);
  expect(stream).toContain('Which one?');
  expect(told).toBe('The user answered: pnpm');
});

it('tells the model when the user skips the question', async () => {
  expect((await ask({ approved: false })).told).toMatch(/dismissed/);
});

it('ignores an answer that is not text, and cuts one that is far too long', async () => {
  expect((await ask({ approved: true, answer: { a: 1 } })).told).toMatch(/gave no answer/);
  expect((await ask({ approved: true, answer: 'x'.repeat(20_000) })).told).toHaveLength(
    'The user answered: '.length + 10_000
  );
});
