import { normalizeContext } from '@earendil-works/pi-ai';
import type {
  Api,
  AssistantMessage,
  ImageContent,
  Message,
  ProviderStreams,
  SimpleStreamOptions,
  TextContent,
  ThinkingLevel,
  Tool
} from '@earendil-works/pi-ai';
import { anthropicMessagesApi } from '@earendil-works/pi-ai/api/anthropic-messages.lazy';
import { googleGenerativeAIApi } from '@earendil-works/pi-ai/api/google-generative-ai.lazy';
import { openAICompletionsApi } from '@earendil-works/pi-ai/api/openai-completions.lazy';
import { openAIResponsesApi } from '@earendil-works/pi-ai/api/openai-responses.lazy';
import { zodSchema, type Schema } from 'ai';
import type { ZodTypeAny } from 'zod';
import type {
  StepCallParams,
  StepExecutionResult,
  StepMessage,
  StepModelCaller,
  StepUsage
} from './types.js';
import type { ToolCallItem } from '../context/types.js';
import type { PiTarget } from '../model/pi.js';
import type { ReasoningEffort } from '../model/router.js';

export interface PiStepAdapterOptions {
  /** Output budget for this route. Thinking on Claude is added on top of it. */
  maxTokens?: number;
  /** Provider reasoning effort, forwarded so thinking models can be budgeted correctly. */
  reasoningEffort?: ReasoningEffort;
}

/** Transient failures are retried this often before the step fails. */
const MAX_RETRIES = 2;

const THINKING_BUDGET_MAP: Record<ThinkingLevel, number> = {
  minimal: 1024,
  low: 2048,
  medium: 8192,
  high: 16384,
  xhigh: 32768,
  max: 64000
};

/** Room a thinking Claude route keeps for the answer itself. */
const MIN_ANSWER_TOKENS = 4096;

/** Each API's SDK loads on its first request, not at startup. */
const APIS: Record<string, ProviderStreams> = {
  'anthropic-messages': anthropicMessagesApi(),
  'google-generative-ai': googleGenerativeAIApi(),
  'openai-completions': openAICompletionsApi(),
  'openai-responses': openAIResponsesApi()
};

type ToolSchema = Pick<Schema<unknown>, 'jsonSchema'> & Partial<Pick<Schema<unknown>, 'validate'>>;

/** Tools declare zod schemas; MCP tools wrap plain JSON Schema. */
function toolSchema(parameters: unknown): ToolSchema {
  if (parameters && typeof parameters === 'object') {
    if ('jsonSchema' in parameters) return parameters as ToolSchema;
    if ('safeParse' in parameters) return zodSchema(parameters as ZodTypeAny);
    if ('type' in parameters) return { jsonSchema: parameters as ToolSchema['jsonSchema'] };
  }
  return { jsonSchema: { type: 'object', properties: {} } };
}

async function toImageContent(
  image: string | Uint8Array | ArrayBuffer | URL,
  mimeType: string | undefined,
  signal?: AbortSignal
): Promise<ImageContent> {
  if (image instanceof URL) {
    // pi-ai only takes inline images.
    const response = await fetch(image, { signal });
    if (!response.ok) throw new Error(`Could not load image attachment (HTTP ${response.status})`);
    return {
      type: 'image',
      data: Buffer.from(await response.arrayBuffer()).toString('base64'),
      mimeType: mimeType ?? response.headers.get('content-type') ?? 'image/png'
    };
  }
  if (typeof image === 'string') {
    const dataUrl = /^data:([^;,]+);base64,(.*)$/s.exec(image);
    return {
      type: 'image',
      data: dataUrl ? dataUrl[2] : image,
      mimeType: dataUrl?.[1] ?? mimeType ?? 'image/png'
    };
  }
  return {
    type: 'image',
    data: Buffer.from(image as Uint8Array).toString('base64'),
    mimeType: mimeType ?? 'image/png'
  };
}

/**
 * Convert the assembled branch to pi-ai messages.
 *
 * An assistant turn that carries pi-ai's own message is replayed from it, which
 * is what puts thinking blocks and their signatures back in front of the model.
 * Any other turn (an older session, a reply without thinking) is rebuilt from
 * its text and tool calls.
 */
async function toPiMessages(messages: StepMessage[], signal?: AbortSignal): Promise<Message[]> {
  const result: Message[] = [];
  const timestamp = Date.now();

  for (const message of messages) {
    if (message.role === 'system') {
      result.push({ role: 'system', content: message.content, timestamp });
    } else if (message.role === 'user') {
      if (typeof message.content === 'string') {
        result.push({ role: 'user', content: message.content, timestamp });
        continue;
      }
      const content: Array<TextContent | ImageContent> = [];
      for (const part of message.content) {
        if (part.type === 'text') content.push({ type: 'text', text: part.text });
        else if (part.type === 'image') {
          content.push(await toImageContent(part.image, part.mimeType, signal));
        }
      }
      result.push({ role: 'user', content, timestamp });
    } else if (message.role === 'assistant') {
      if (message.providerMessage) {
        result.push(message.providerMessage);
        continue;
      }
      const parts =
        typeof message.content === 'string'
          ? [{ type: 'text' as const, text: message.content }]
          : message.content;
      const content: AssistantMessage['content'] = [];
      for (const part of parts) {
        if (part.type === 'text') content.push({ type: 'text', text: part.text });
        else if (part.type === 'tool-call') {
          content.push({
            type: 'toolCall',
            id: part.toolCallId,
            name: part.toolName,
            arguments: (part.args ?? {}) as Record<string, never>
          });
        }
      }
      result.push({
        role: 'assistant',
        content,
        // Unknown origin: pi-ai then normalizes tool call ids for the target.
        api: '',
        provider: '',
        model: '',
        usage: {
          input: 0,
          output: 0,
          cacheRead: 0,
          cacheWrite: 0,
          totalTokens: 0,
          cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 }
        },
        stopReason: 'stop',
        timestamp
      });
    } else {
      for (const part of message.content) {
        const text = typeof part.result === 'string' ? part.result : JSON.stringify(part.result);
        result.push({
          role: 'toolResult',
          toolCallId: part.toolCallId,
          toolName: part.toolName,
          content: [{ type: 'text', text: text ?? '' }],
          isError: part.isError === true,
          timestamp
        });
      }
    }
  }

  return result;
}

/** Whether replaying `message` tells the model anything its text and tool calls do not. */
function needsReplay(message: AssistantMessage): boolean {
  return message.content.some(
    (block) =>
      block.type === 'thinking' ||
      (block.type === 'text' && block.textSignature) ||
      (block.type === 'toolCall' && block.thoughtSignature)
  );
}

function toStepUsage({ usage }: AssistantMessage): StepUsage | undefined {
  // pi-ai reports zeros when the provider sent no usage. That is "not counted",
  // and a context meter must not read it as an empty context.
  if (!usage.totalTokens) return undefined;
  return {
    promptTokens: usage.input + usage.cacheRead + usage.cacheWrite,
    completionTokens: usage.output,
    totalTokens: usage.totalTokens
  };
}

/**
 * Runs one model step through pi-ai.
 *
 * Only tool schemas reach the model: execution authority belongs exclusively to
 * AgentLoopEngine.
 */
export class PiStepAdapter implements StepModelCaller {
  constructor(
    private readonly target: PiTarget,
    private readonly options: PiStepAdapterOptions = {}
  ) {}

  private streamOptions(signal?: AbortSignal): SimpleStreamOptions {
    const { model, apiKey } = this.target;
    const { reasoningEffort } = this.options;
    const reasoning = reasoningEffort === 'none' ? undefined : reasoningEffort;
    let maxTokens = this.options.maxTokens;
    let thinkingBudgets: SimpleStreamOptions['thinkingBudgets'];

    if (reasoning && model.api === 'anthropic-messages') {
      const budget = THINKING_BUDGET_MAP[reasoning];
      const adaptive = (model.compat as { forceAdaptiveThinking?: boolean } | undefined)
        ?.forceAdaptiveThinking;
      if (maxTokens !== undefined) {
        // Claude's thinking is spent from the output budget. pi-ai adds the room
        // itself for a fixed budget, but not for adaptive thinking.
        maxTokens = Math.max(maxTokens, MIN_ANSWER_TOKENS) + (adaptive ? budget : 0);
      }
      // pi-ai's fixed budgets stop at `high`, which then stands for all above it.
      thinkingBudgets = {
        ...THINKING_BUDGET_MAP,
        high: Math.max(budget, THINKING_BUDGET_MAP.high)
      };
    }

    return {
      apiKey,
      signal,
      maxTokens,
      reasoning,
      thinkingBudgets,
      maxRetries: MAX_RETRIES,
      identity: { userAgent: { custom: 'SuperIU' } }
    };
  }

  public async callStep(params: StepCallParams): Promise<StepExecutionResult> {
    const { model, apiKey } = this.target;
    if (model.api === 'anthropic-messages' && apiKey.includes('sk-ant-oat')) {
      // pi-ai would present SuperIU as Claude Code to make such a token work.
      throw new Error('Claude subscription tokens are not supported. Use an Anthropic API key.');
    }

    const schemas = new Map<string, ToolSchema>();
    const tools: Tool[] = [];
    for (const [name, definition] of Object.entries(params.tools ?? {})) {
      const { description, parameters } = (definition ?? {}) as {
        description?: string;
        parameters?: unknown;
      };
      const schema = toolSchema(parameters);
      schemas.set(name, schema);
      tools.push({ name, description: description ?? '', parameters: schema.jsonSchema });
    }

    const stream = APIS[model.api].streamSimple(
      model,
      normalizeContext({
        systemPrompt: params.system,
        messages: await toPiMessages(params.messages, params.signal),
        tools
      }),
      this.streamOptions(params.signal)
    );

    let text = '';
    const toolCalls: ToolCallItem[] = [];

    for await (const event of stream) {
      if (params.signal?.aborted) break;

      if (event.type === 'text_delta') {
        text += event.delta;
        params.onChunk?.(event.delta);
      } else if (event.type === 'thinking_delta') {
        if (event.delta) params.onReasoning?.(event.delta);
      } else if (event.type === 'toolcall_end') {
        const { id, name, arguments: args, argumentsError } = event.toolCall;
        const item: ToolCallItem = { id, name, args };
        const checked = argumentsError ? undefined : await schemas.get(name)?.validate?.(args);
        if (argumentsError) item.argsError = argumentsError;
        else if (checked?.success) item.args = checked.value as ToolCallItem['args'];
        else if (checked) item.argsError = checked.error.message;
        toolCalls.push(item);
        params.onToolCall?.(name, item.args);
      }
    }

    // A stopped turn keeps what had already streamed. Its pi-ai message is left
    // out: pi-ai never replays an aborted reply, and the text would go with it.
    if (params.signal?.aborted) return { text, toolCalls };

    const message = await stream.result();
    if (message.stopReason === 'error' || message.stopReason === 'aborted') {
      throw new Error(message.errorMessage || 'The model request failed');
    }

    return {
      text,
      toolCalls,
      finishReason: message.stopReason === 'toolUse' ? 'tool-calls' : message.stopReason,
      usage: toStepUsage(message),
      ...(needsReplay(message) ? { providerMessage: message } : {})
    };
  }
}

export interface MockStepDefinition {
  text?: string;
  toolCalls?: ToolCallItem[];
  delayMs?: number;
  throwError?: Error;
}

export class MockStepAdapter implements StepModelCaller {
  private steps: MockStepDefinition[];
  private currentStepIndex = 0;

  constructor(steps: MockStepDefinition[] = []) {
    this.steps = [...steps];
  }

  public addStep(step: MockStepDefinition): void {
    this.steps.push(step);
  }

  public reset(): void {
    this.currentStepIndex = 0;
  }

  public async callStep(params: StepCallParams): Promise<StepExecutionResult> {
    if (params.signal?.aborted) {
      throw new Error('AbortError: The operation was aborted');
    }

    const step = this.steps[this.currentStepIndex] || {
      text: 'Mock response complete.',
      toolCalls: []
    };
    this.currentStepIndex++;

    if (step.delayMs && step.delayMs > 0) {
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(resolve, step.delayMs);
        params.signal?.addEventListener('abort', () => {
          clearTimeout(timer);
          reject(new Error('AbortError: The operation was aborted'));
        }, { once: true });
      });
    }

    if (step.throwError) {
      throw step.throwError;
    }

    const text = step.text || '';
    if (text) {
      params.onChunk?.(text);
    }

    const toolCalls = step.toolCalls || [];
    for (const tc of toolCalls) {
      params.onToolCall?.(tc.name, tc.args);
    }

    return {
      text,
      toolCalls,
      finishReason: toolCalls.length > 0 ? 'tool-calls' : 'stop',
      usage: { promptTokens: 10, completionTokens: 10, totalTokens: 20 }
    };
  }
}
