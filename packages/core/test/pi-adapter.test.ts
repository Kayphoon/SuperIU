import * as fs from 'node:fs';
import * as http from 'node:http';
import * as os from 'node:os';
import * as path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { z } from 'zod';
import {
  AgentLoopEngine,
  AgentRunner,
  ContextAssembler,
  PiStepAdapter,
  SessionManager,
  type ModelRoute,
  type StepCallParams,
  type ToolDefinition
} from '../src/index.js';

/**
 * Every test talks to a local HTTP server speaking the provider's own stream
 * format, so assertions are on the bytes that leave the process.
 */
interface Captured {
  url: string;
  headers: http.IncomingHttpHeaders;
  body: any;
}

type Reply = Array<Record<string, unknown>> | { status: number; body: unknown } | 'hang';

let server: http.Server;
let origin: string;
let requests: Captured[];
let replies: Reply[];
let tmpDir: string;

beforeEach(async () => {
  requests = [];
  replies = [];
  tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'superiu-pi-'));
  server = http.createServer((req, res) => {
    let raw = '';
    req.on('data', (chunk) => (raw += chunk));
    req.on('end', () => {
      requests.push({ url: req.url ?? '', headers: req.headers, body: JSON.parse(raw) });
      const reply = replies.shift();
      if (!reply) throw new Error('unexpected request');
      if (reply !== 'hang' && !Array.isArray(reply)) {
        res.writeHead(reply.status, { 'content-type': 'application/json' });
        res.end(JSON.stringify(reply.body));
        return;
      }
      res.writeHead(200, { 'content-type': 'text/event-stream' });
      if (reply === 'hang') {
        res.write(sse(chunk({ content: 'partial' })));
        return;
      }
      for (const event of reply) res.write(sse(event));
      if (req.url?.endsWith('/chat/completions')) res.write('data: [DONE]\n\n');
      res.end();
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  origin = `http://127.0.0.1:${(server.address() as { port: number }).port}`;
});

afterEach(async () => {
  server.closeAllConnections();
  await new Promise((resolve) => server.close(resolve));
  fs.rmSync(tmpDir, { recursive: true, force: true });
  vi.unstubAllEnvs();
});

const sse = (event: Record<string, unknown>) =>
  `${typeof event.type === 'string' ? `event: ${event.type}\n` : ''}data: ${JSON.stringify(event)}\n\n`;

function adapter(route: Partial<ModelRoute> & { provider: string }): PiStepAdapter {
  const full: ModelRoute = {
    model: 'claude-sonnet-4-5-20250929',
    baseURL: `${origin}/v1`,
    apiKey: 'test-key',
    maxTokens: 2048,
    ...route
  };
  return new PiStepAdapter(AgentRunner.createModel(full, { apiKey: 'unused' }), {
    maxTokens: full.maxTokens,
    reasoningEffort: full.reasoningEffort
  });
}

const ask = (extra: Partial<StepCallParams> = {}): StepCallParams => ({
  system: 'sys',
  messages: [{ role: 'user', content: 'hi' }],
  ...extra
});

// --- Provider stream fixtures ------------------------------------------------

function claudeReply(
  blocks: Array<
    | { thinking: string; signature: string }
    | { redacted: string }
    | { text: string }
    | { tool: string; id: string; json: string }
  >
): Reply {
  const events: Array<Record<string, unknown>> = [
    {
      type: 'message_start',
      message: {
        id: 'msg_1',
        type: 'message',
        role: 'assistant',
        model: 'claude-sonnet-4-5-20250929',
        content: [],
        stop_reason: null,
        usage: {
          input_tokens: 10,
          output_tokens: 1,
          cache_read_input_tokens: 100,
          cache_creation_input_tokens: 5
        }
      }
    }
  ];
  let usesTool = false;
  blocks.forEach((block, index) => {
    const start = (content_block: unknown) =>
      events.push({ type: 'content_block_start', index, content_block });
    const delta = (d: unknown) => events.push({ type: 'content_block_delta', index, delta: d });
    if ('thinking' in block) {
      start({ type: 'thinking', thinking: '', signature: '' });
      delta({ type: 'thinking_delta', thinking: block.thinking });
      delta({ type: 'signature_delta', signature: block.signature });
    } else if ('redacted' in block) {
      start({ type: 'redacted_thinking', data: block.redacted });
    } else if ('text' in block) {
      start({ type: 'text', text: '' });
      delta({ type: 'text_delta', text: block.text });
    } else {
      usesTool = true;
      start({ type: 'tool_use', id: block.id, name: block.tool, input: {} });
      delta({ type: 'input_json_delta', partial_json: block.json });
    }
    events.push({ type: 'content_block_stop', index });
  });
  events.push(
    {
      type: 'message_delta',
      delta: { stop_reason: usesTool ? 'tool_use' : 'end_turn' },
      usage: { output_tokens: 20 }
    },
    { type: 'message_stop' }
  );
  return events;
}

const chunk = (delta: Record<string, unknown>, finish_reason: string | null = null) => ({
  id: 'chatcmpl-1',
  object: 'chat.completion.chunk',
  created: 0,
  model: 'm',
  choices: [{ index: 0, delta, finish_reason }]
});

const chatTool = (name: string, args: string): Reply => [
  chunk({
    tool_calls: [{ index: 0, id: 'call_1', type: 'function', function: { name, arguments: args } }]
  }),
  chunk({}, 'tool_calls')
];

// --- Thinking survives the session -------------------------------------------

describe('thinking replay through the session', () => {
  const lookup = (execute: () => Promise<string> = async () => 'result') => ({
    lookup: { description: 'd', parameters: z.object({ q: z.string() }), execute } as ToolDefinition
  });

  function engineFor(session: SessionManager, route: Parameters<typeof adapter>[0]) {
    return new AgentLoopEngine({
      session,
      assembler: new ContextAssembler({ session, workspaceDir: tmpDir, memoryDir: tmpDir }),
      stepCaller: adapter(route),
      tools: lookup(),
      workspaceDir: tmpDir
    });
  }

  const claudeRoute = { provider: 'anthropic', reasoningEffort: 'medium' } as const;
  const thoughtful = () =>
    claudeReply([
      { thinking: 'I should look it up', signature: 'SIG-1' },
      { redacted: 'OPAQUE' },
      { text: 'Looking.' },
      { tool: 'lookup', id: 'toolu_1', json: '{"q":"x"}' }
    ]);

  it('sends Claude its thinking, signatures and redacted blocks back on the next step', async () => {
    replies = [thoughtful(), claudeReply([{ text: 'Done.' }])];
    const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });

    const result = await engineFor(session, claudeRoute).run('go');

    expect(result.finalText).toBe('Done.');
    expect(requests[1].body.messages[1]).toEqual({
      role: 'assistant',
      content: [
        { type: 'thinking', thinking: 'I should look it up', signature: 'SIG-1' },
        { type: 'redacted_thinking', data: 'OPAQUE' },
        { type: 'text', text: 'Looking.' },
        { type: 'tool_use', id: 'toolu_1', name: 'lookup', input: { q: 'x' } }
      ]
    });
    expect(requests[1].body.messages[2].content[0]).toMatchObject({
      type: 'tool_result',
      tool_use_id: 'toolu_1',
      content: 'result'
    });
  });

  it('still does after the session is reloaded from disk', async () => {
    replies = [thoughtful(), claudeReply([{ text: 'Done.' }]), claudeReply([{ text: 'Sure.' }])];
    const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });
    await engineFor(session, claudeRoute).run('go');

    const reloaded = SessionManager.open(session.getFilePath()!);
    await engineFor(reloaded, claudeRoute).run('and again');

    expect(requests[2].body.messages[1].content[0]).toEqual({
      type: 'thinking',
      thinking: 'I should look it up',
      signature: 'SIG-1'
    });
    // A reply without thinking has nothing to replay and is not stored twice.
    const stored = reloaded.buildSessionContext().filter((m) => m.role === 'assistant');
    expect(stored.map((m) => Boolean(m.providerMessage))).toEqual([true, false, false]);
  });

  it('drops the thinking but keeps the turn when the model changes mid-session', async () => {
    replies = [
      thoughtful(),
      claudeReply([{ text: 'Done.' }]),
      [chunk({ content: 'Hello from another model' }), chunk({}, 'stop')]
    ];
    const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });
    await engineFor(session, claudeRoute).run('go');
    await engineFor(session, { provider: 'openai', model: 'other' }).run('switch');

    const sent = requests[2].body.messages;
    expect(JSON.stringify(sent)).not.toContain('I should look it up');
    expect(JSON.stringify(sent)).not.toContain('SIG-1');
    expect(sent[2]).toMatchObject({
      role: 'assistant',
      content: 'Looking.',
      tool_calls: [{ id: 'toolu_1', function: { name: 'lookup', arguments: '{"q":"x"}' } }]
    });
    expect(sent[3]).toMatchObject({ role: 'tool', tool_call_id: 'toolu_1', content: 'result' });
  });

  it('rebuilds turns of a session written before replies were stored', async () => {
    replies = [claudeReply([{ text: 'ok' }])];
    const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });
    session.appendMessages([
      { role: 'user', content: 'old question' },
      { role: 'assistant', content: 'old text', toolCalls: [{ id: 'a|b', name: 'lookup', args: { q: 'x' } }] },
      { role: 'tool', toolResults: [{ toolCallId: 'a|b', name: 'lookup', result: 'old result' }] }
    ]);
    const lines = fs.readFileSync(session.getFilePath()!, 'utf-8');
    expect(lines).not.toContain('providerMessage');

    await engineFor(SessionManager.open(session.getFilePath()!), claudeRoute).run('next');

    const sent = requests[0].body.messages;
    expect(sent[1].content).toEqual([
      { type: 'text', text: 'old text' },
      { type: 'tool_use', id: 'a_b', name: 'lookup', input: { q: 'x' } }
    ]);
    expect(sent[2].content[0]).toMatchObject({ type: 'tool_result', tool_use_id: 'a_b' });
  });

  it('leaves out a stored tool call that never got a result', async () => {
    const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });
    replies = [thoughtful()];
    const step = await adapter(claudeRoute).callStep(ask({ tools: lookup() }));
    session.appendMessage({ role: 'user', content: 'go' });
    session.appendMessage({
      role: 'assistant',
      content: step.text,
      toolCalls: step.toolCalls,
      providerMessage: step.providerMessage
    });

    const assembler = new ContextAssembler({ session, workspaceDir: tmpDir, memoryDir: tmpDir });
    const [, assistant] = (await assembler.assemble()).coreMessages;

    expect(assistant.providerMessage?.content.map((block) => block.type)).toEqual([
      'thinking',
      'thinking',
      'text'
    ]);
  });
});

// --- The four wire formats ---------------------------------------------------

describe('PiStepAdapter', () => {
  it('Anthropic: endpoint, key, thinking budget, cache markers and usage', async () => {
    replies = [claudeReply([{ thinking: 'hm', signature: 's' }, { text: 'hey' }])];
    const reasoning: string[] = [];
    const chunks: string[] = [];

    const result = await adapter({
      provider: 'anthropic',
      reasoningEffort: 'medium',
      maxTokens: 4096
    }).callStep(ask({ onReasoning: (c) => reasoning.push(c), onChunk: (c) => chunks.push(c) }));

    expect(requests[0].url).toMatch(/^\/v1\/messages(\?|$)/);
    expect(requests[0].headers['x-api-key']).toBe('test-key');
    expect(requests[0].headers['user-agent']).toBe('SuperIU');
    expect(requests[0].body.thinking).toMatchObject({ type: 'enabled', budget_tokens: 8192 });
    expect(requests[0].body.max_tokens).toBe(12288);
    expect(requests[0].body.system[0].cache_control).toEqual({ type: 'ephemeral' });
    expect(reasoning).toEqual(['hm']);
    expect(chunks).toEqual(['hey']);
    expect(result).toMatchObject({
      text: 'hey',
      toolCalls: [],
      finishReason: 'stop',
      // Cached input is part of the context the meter shows.
      usage: { promptTokens: 115, completionTokens: 20, totalTokens: 135 }
    });
  });

  it('Anthropic: uses adaptive thinking on models that refuse a fixed budget', async () => {
    replies = [claudeReply([{ text: 'hey' }])];
    await adapter({
      provider: 'anthropic',
      model: 'claude-opus-4-7',
      reasoningEffort: 'high',
      maxTokens: 8192
    }).callStep(ask());

    expect(requests[0].body.thinking.type).toBe('adaptive');
    expect(requests[0].body.output_config).toEqual({ effort: 'high' });
    expect(requests[0].body.max_tokens).toBe(24576);
  });

  it('Anthropic: says nothing about thinking without an effort, and disables it on `none`', async () => {
    replies = [claudeReply([{ text: 'a' }]), claudeReply([{ text: 'b' }])];
    await adapter({ provider: 'anthropic' }).callStep(ask());
    await adapter({ provider: 'anthropic', reasoningEffort: 'none' }).callStep(ask());

    expect(requests[0].body).not.toHaveProperty('thinking');
    expect(requests[0].body.max_tokens).toBe(2048);
    expect(requests[1].body.thinking).toEqual({ type: 'disabled' });
  });

  it('Anthropic: refuses a Claude subscription token instead of posing as Claude Code', async () => {
    await expect(
      adapter({ provider: 'anthropic', apiKey: 'sk-ant-oat01-x' }).callStep(ask())
    ).rejects.toThrow('not supported');
    expect(requests).toHaveLength(0);
  });

  it('OpenAI-compatible: keeps to fields a custom gateway knows and replays reasoning_content', async () => {
    replies = [
      [chunk({ reasoning_content: 'let me think' }), chunk({ content: 'hey' }), chunk({}, 'stop')],
      [chunk({ content: 'again' }), chunk({}, 'stop')]
    ];
    const relay = adapter({ provider: 'openai', model: 'relay-model', reasoningEffort: 'xhigh' });
    const first = await relay.callStep(ask());

    expect(requests[0].url).toBe('/v1/chat/completions');
    expect(requests[0].headers.authorization).toBe('Bearer test-key');
    expect(requests[0].body).toMatchObject({
      model: 'relay-model',
      max_tokens: 2048,
      reasoning_effort: 'xhigh',
      messages: [
        { role: 'system', content: 'sys' },
        { role: 'user', content: 'hi' }
      ]
    });
    expect(requests[0].body).not.toHaveProperty('store');
    expect(requests[0].body).not.toHaveProperty('max_completion_tokens');
    // The gateway reported no usage: unknown, not zero.
    expect(first.usage).toBeUndefined();

    await relay.callStep(
      ask({
        messages: [
          { role: 'user', content: 'hi' },
          { role: 'assistant', content: first.text, providerMessage: first.providerMessage },
          { role: 'user', content: 'more' }
        ]
      })
    );
    expect(requests[1].body.messages[2]).toMatchObject({
      role: 'assistant',
      content: 'hey',
      reasoning_content: 'let me think'
    });
  });

  it('OpenAI Responses: replays the encrypted reasoning item', async () => {
    const item = {
      type: 'reasoning',
      id: 'rs_1',
      summary: [{ type: 'summary_text', text: 'hm' }],
      encrypted_content: 'ENC'
    };
    const message = {
      type: 'message',
      id: 'msg_1',
      role: 'assistant',
      status: 'completed',
      content: [{ type: 'output_text', text: 'hey', annotations: [] }]
    };
    const reply: Reply = [
      { type: 'response.created', response: { id: 'resp_1' } },
      { type: 'response.output_item.added', output_index: 0, item: { ...item, summary: [] } },
      { type: 'response.output_item.done', output_index: 0, item },
      { type: 'response.output_item.added', output_index: 1, item: { ...message, content: [] } },
      {
        type: 'response.content_part.added',
        output_index: 1,
        content_index: 0,
        item_id: 'msg_1',
        part: { type: 'output_text', text: '', annotations: [] }
      },
      {
        type: 'response.output_text.delta',
        output_index: 1,
        content_index: 0,
        item_id: 'msg_1',
        delta: 'hey'
      },
      { type: 'response.output_item.done', output_index: 1, item: message },
      {
        type: 'response.completed',
        response: {
          id: 'resp_1',
          status: 'completed',
          usage: { input_tokens: 5, output_tokens: 2, total_tokens: 7 }
        }
      }
    ];
    replies = [reply, reply];
    const responses = adapter({ provider: 'responses', model: 'gpt-5.5', reasoningEffort: 'low' });
    const first = await responses.callStep(ask());

    expect(first.text).toBe('hey');
    expect(requests[0].url).toBe('/v1/responses');
    expect(requests[0].body.reasoning.effort).toBe('low');
    expect(requests[0].body.include).toEqual(['reasoning.encrypted_content']);

    await responses.callStep(
      ask({
        messages: [
          { role: 'user', content: 'hi' },
          { role: 'assistant', content: 'hey', providerMessage: first.providerMessage },
          { role: 'user', content: 'more' }
        ]
      })
    );
    expect(requests[1].body.input).toContainEqual(expect.objectContaining({ encrypted_content: 'ENC' }));
  });

  it('Google: sends the thought signature of a tool call back', async () => {
    const part = { functionCall: { name: 'lookup', args: { q: 'x' }, id: 'g1' }, thoughtSignature: 'R1NJRw==' };
    const usageMetadata = { promptTokenCount: 5, candidatesTokenCount: 2, totalTokenCount: 7 };
    replies = [
      [{ candidates: [{ content: { role: 'model', parts: [part] }, finishReason: 'STOP' }], usageMetadata }],
      [{ candidates: [{ content: { role: 'model', parts: [{ text: 'ok' }] }, finishReason: 'STOP' }], usageMetadata }]
    ];
    const gemini = adapter({
      provider: 'google',
      model: 'gemini-3.5-flash',
      baseURL: `${origin}/v1beta`,
      reasoningEffort: 'low'
    });
    const tools = { lookup: { description: 'd', parameters: z.object({ q: z.string() }) } };
    const first = await gemini.callStep(ask({ tools }));

    expect(requests[0].url).toContain('/v1beta/models/gemini-3.5-flash:streamGenerateContent');
    expect(requests[0].headers['x-goog-api-key']).toBe('test-key');
    expect(first.finishReason).toBe('tool-calls');
    const [{ id }] = first.toolCalls;

    await gemini.callStep(
      ask({
        tools,
        messages: [
          { role: 'user', content: 'hi' },
          {
            role: 'assistant',
            content: [{ type: 'tool-call', toolCallId: id, toolName: 'lookup', args: { q: 'x' } }],
            providerMessage: first.providerMessage
          },
          {
            role: 'tool',
            content: [{ type: 'tool-result', toolCallId: id, toolName: 'lookup', result: 'r' }]
          }
        ]
      })
    );
    expect(requests[1].body.contents[1].parts[0].thoughtSignature).toBe('R1NJRw==');
  });

  it('sends pictures inline', async () => {
    replies = [claudeReply([{ text: 'nice' }])];
    await adapter({ provider: 'anthropic' }).callStep(
      ask({
        messages: [
          {
            role: 'user',
            content: [
              { type: 'image', image: Buffer.from('png'), mimeType: 'image/png' },
              { type: 'image', image: 'data:image/jpeg;base64,ZmFrZQ==' }
            ]
          }
        ]
      })
    );
    const sources = requests[0].body.messages[0].content.map((c: any) => c.source);
    expect(sources).toEqual([
      { type: 'base64', media_type: 'image/png', data: Buffer.from('png').toString('base64') },
      { type: 'base64', media_type: 'image/jpeg', data: 'ZmFrZQ==' }
    ]);
  });

  describe('tool calls', () => {
    const readFile = {
      read: {
        description: 'Read',
        parameters: z.object({ path: z.string(), limit: z.number().optional().default(200) }),
        execute: async (args: unknown) => JSON.stringify(args)
      } as ToolDefinition
    };

    it('declares zod and MCP tools as JSON Schema and applies zod defaults', async () => {
      replies = [chatTool('read', '{"path":"a.ts"}')];
      const seen: unknown[] = [];
      const { toolCalls } = await adapter({ provider: 'openai', model: 'm' }).callStep(
        ask({
          tools: {
            ...readFile,
            mcp: { description: 'M', parameters: { jsonSchema: { type: 'object', properties: { a: {} } } } }
          },
          onToolCall: (name, args) => seen.push([name, args])
        })
      );

      const [read, mcp] = requests[0].body.tools.map((t: any) => t.function);
      expect(read.parameters).toMatchObject({
        type: 'object',
        properties: { path: { type: 'string' }, limit: { type: 'number', default: 200 } },
        required: ['path']
      });
      expect(mcp.parameters).toEqual({ type: 'object', properties: { a: {} } });
      expect(toolCalls).toEqual([{ id: 'call_1', name: 'read', args: { path: 'a.ts', limit: 200 } }]);
      expect(seen).toEqual([['read', { path: 'a.ts', limit: 200 }]]);
    });

    it.each([
      ['a schema mismatch', '{"path":1}'],
      ['broken JSON', '{"path":']
    ])('answers %s with an error the model can correct, without reviewing or running it', async (_, args) => {
      replies = [chatTool('read', args), [chunk({ content: 'sorry' }), chunk({}, 'stop')]];
      const execute = vi.fn();
      const review = vi.fn();
      const session = SessionManager.create({ workspaceDir: tmpDir, cwd: tmpDir });
      const engine = new AgentLoopEngine({
        session,
        assembler: new ContextAssembler({ session, workspaceDir: tmpDir, memoryDir: tmpDir }),
        stepCaller: adapter({ provider: 'openai', model: 'm' }),
        tools: { read: { ...readFile.read, execute } },
        reviewer: { review } as never,
        workspaceDir: tmpDir
      });

      const result = await engine.run('go');

      expect(result.finalText).toBe('sorry');
      expect(execute).not.toHaveBeenCalled();
      expect(review).not.toHaveBeenCalled();
      expect(requests[1].body.messages.at(-1).content).toContain('Invalid arguments');
    });
  });

  it('fails the step with the provider message, after retrying a transient error', async () => {
    const overloaded = { status: 503, body: { error: { message: 'overloaded' } } };
    replies = [overloaded, [chunk({ content: 'ok' }), chunk({}, 'stop')]];
    const relay = adapter({ provider: 'openai', model: 'm' });
    expect((await relay.callStep(ask())).text).toBe('ok');

    replies = [{ status: 401, body: { error: { message: 'bad key' } } }];
    await expect(relay.callStep(ask())).rejects.toThrow('bad key');
  });

  it('keeps the text already streamed when the turn is stopped', async () => {
    replies = ['hang'];
    const controller = new AbortController();
    const result = await adapter({ provider: 'openai', model: 'm' }).callStep(
      ask({ signal: controller.signal, onChunk: () => controller.abort() })
    );
    expect(result).toEqual({ text: 'partial', toolCalls: [] });
  });
});
