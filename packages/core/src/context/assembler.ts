import * as fs from 'node:fs';
import type { CoreMessage, CoreAssistantMessage, CoreToolMessage, CoreUserMessage, CoreSystemMessage } from 'ai';
import type { SessionManager } from '../session/manager.js';
import type { StepMessage } from '../loop/types.js';
import type { ContextMessage, AssembledContext, ToolCallItem, ToolResultItem } from './types.js';
import { SystemPromptBuilder } from './builder.js';
import { ContextCompactor } from './compactor.js';

export interface ContextAssemblerOptions {
  session: SessionManager;
  promptBuilder?: SystemPromptBuilder;
  compactor?: ContextCompactor;
  workspaceDir?: string;
  memoryDir?: string;
  customInstructions?: string;
  /** Optional posture modifier (e.g. emotion state) appended to the system prompt. */
  getPostureModifier?: () => string;
}

export interface AssembleOptions {
  leafId?: string | null;
  limit?: number;
}

export class ContextAssembler {
  public session: SessionManager;
  public promptBuilder: SystemPromptBuilder;
  public compactor: ContextCompactor;
  public getPostureModifier?: () => string;

  constructor(options: ContextAssemblerOptions) {
    this.session = options.session;
    this.getPostureModifier = options.getPostureModifier;
    this.promptBuilder =
      options.promptBuilder ||
      new SystemPromptBuilder({
        workspaceDir: options.workspaceDir,
        memoryDir: options.memoryDir,
        customInstructions: options.customInstructions
      });
    this.compactor = options.compactor || new ContextCompactor();
  }

  /**
   * Assemble one model step: dynamic system prompt + the active branch's linear
   * message history reconstructed from the JSONL session tree.
   */
  public async assemble(
    options: AssembleOptions = {}
  ): Promise<AssembledContext & { coreMessages: StepMessage[] }> {
    const workstation = this.promptBuilder.workstationInfo();
    const basePrompt = await this.promptBuilder.build();
    const posture = this.getPostureModifier?.() ?? '';
    const systemPrompt = posture ? `${basePrompt}\n${posture}` : basePrompt;

    const branchMessages = this.session.buildSessionContext(options.leafId);
    const windowed =
      options.limit && options.limit > 0 && options.limit < branchMessages.length
        ? branchMessages.slice(branchMessages.length - options.limit)
        : branchMessages;

    const compactedMessages = this.compactor.pruneHistory(windowed);
    const coreMessages = this.toCoreMessages(compactedMessages);

    return {
      systemPrompt,
      workstation,
      messages: compactedMessages,
      coreMessages
    };
  }

  public toCoreMessages(messages: ContextMessage[]): StepMessage[] {
    const coreMessages: StepMessage[] = [];

    for (const msg of messages) {
      if (msg.role === 'user') {
        if (msg.attachments && msg.attachments.length > 0) {
          const parts: Array<
            | { type: 'text'; text: string }
            | { type: 'image'; image: string | Uint8Array | Buffer | URL; mimeType?: string }
          > = [];

          if (msg.content) {
            parts.push({ type: 'text', text: msg.content });
          }

          for (const att of msg.attachments) {
            if (att.type === 'image') {
              if (att.data) {
                parts.push({
                  type: 'image',
                  image: att.data,
                  mimeType: att.mimeType
                });
              } else if (att.path) {
                try {
                  const buf = fs.readFileSync(att.path);
                  parts.push({
                    type: 'image',
                    image: buf,
                    mimeType: att.mimeType
                  });
                } catch {
                  if (att.url) {
                    try {
                      parts.push({
                        type: 'image',
                        image: new URL(att.url),
                        mimeType: att.mimeType
                      });
                    } catch {}
                  }
                }
              } else if (att.url) {
                try {
                  parts.push({
                    type: 'image',
                    image: new URL(att.url),
                    mimeType: att.mimeType
                  });
                } catch {}
              }
            }
          }

          coreMessages.push({
            role: 'user',
            content: parts.length > 0 ? parts : (msg.content ?? '')
          } as CoreUserMessage);
        } else {
          coreMessages.push({
            role: 'user',
            content: msg.content ?? ''
          } as CoreUserMessage);
        }
      } else if (msg.role === 'assistant') {
        const replay = this.replayFields(msg);
        if (msg.toolCalls && msg.toolCalls.length > 0) {
          const parts: Array<
            | { type: 'text'; text: string }
            | { type: 'tool-call'; toolCallId: string; toolName: string; args: unknown }
          > = [];

          if (msg.content) {
            parts.push({ type: 'text', text: msg.content });
          }

          for (const tc of msg.toolCalls) {
            parts.push({
              type: 'tool-call',
              toolCallId: tc.id,
              toolName: tc.name,
              args: tc.args
            });
          }

          coreMessages.push({
            role: 'assistant',
            content: parts,
            ...replay
          } as CoreAssistantMessage);
        } else {
          coreMessages.push({
            role: 'assistant',
            content: msg.content ?? '',
            ...replay
          } as CoreAssistantMessage);
        }
      } else if (msg.role === 'tool') {
        if (msg.toolResults && msg.toolResults.length > 0) {
          coreMessages.push({
            role: 'tool',
            content: msg.toolResults.map((tr) => ({
              type: 'tool-result',
              toolCallId: tr.toolCallId,
              toolName: tr.name,
              result: tr.result,
              isError: tr.isError
            }))
          } as CoreToolMessage);
        }
      } else if (msg.role === 'system') {
        coreMessages.push({
          role: 'system',
          content: msg.content ?? ''
        } as CoreSystemMessage);
      }
    }

    return coreMessages;
  }

  /**
   * The provider's own reply for a turn that has one, without the tool calls the
   * session dropped because they never got a result.
   */
  private replayFields(msg: ContextMessage): Pick<StepMessage, 'providerMessage'> {
    if (!msg.providerMessage) return {};
    const settled = new Set(msg.toolCalls?.map((call) => call.id));
    return {
      providerMessage: {
        ...msg.providerMessage,
        content: msg.providerMessage.content.filter(
          (block) => block.type !== 'toolCall' || settled.has(block.id)
        )
      }
    };
  }

  public fromCoreMessage(msg: CoreMessage): Omit<ContextMessage, 'id' | 'createdAt'> {
    if (msg.role === 'user') {
      return {
        role: 'user',
        content: typeof msg.content === 'string' ? msg.content : JSON.stringify(msg.content)
      };
    }

    if (msg.role === 'assistant') {
      if (typeof msg.content === 'string') {
        return {
          role: 'assistant',
          content: msg.content
        };
      }

      let text = '';
      const toolCalls: ToolCallItem[] = [];

      for (const part of msg.content) {
        if (part.type === 'text') {
          text += part.text;
        } else if (part.type === 'tool-call') {
          toolCalls.push({
            id: part.toolCallId,
            name: part.toolName,
            args: (part.args as Record<string, unknown>) || {}
          });
        }
      }

      return {
        role: 'assistant',
        content: text || undefined,
        toolCalls: toolCalls.length > 0 ? toolCalls : undefined
      };
    }

    if (msg.role === 'tool') {
      const toolResults: ToolResultItem[] = [];
      for (const part of msg.content) {
        if (part.type === 'tool-result') {
          toolResults.push({
            toolCallId: part.toolCallId,
            name: part.toolName,
            result: part.result,
            isError: part.isError
          });
        }
      }

      return {
        role: 'tool',
        toolResults
      };
    }

    return {
      role: 'system',
      content: msg.content
    };
  }
}
