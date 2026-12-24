import type { AssistantMessage } from '@earendil-works/pi-ai';
import type { MessageAttachment, PersistedMessage } from '../session/types.js';

export type MessageRole = 'system' | 'user' | 'assistant' | 'tool';

export interface ToolCallItem {
  id: string;
  name: string;
  args: Record<string, unknown>;
  /** Why `args` cannot be used. The call is answered with this instead of being run. */
  argsError?: string;
}

export interface ToolResultItem {
  toolCallId: string;
  name: string;
  result: unknown;
  isError?: boolean;
}

export interface ContextMessage {
  id: string;
  role: MessageRole;
  content?: string;
  toolCalls?: ToolCallItem[];
  toolResults?: ToolResultItem[];
  attachments?: MessageAttachment[];
  /** See {@link PersistedMessage.providerMessage}. */
  providerMessage?: AssistantMessage;
  createdAt: number;
}

export interface WorkstationInfo {
  os: string;
  arch: string;
  nodeVersion: string;
  cwd: string;
  gitBranch?: string;
  timestamp: string;
}

export interface LayeredDirectives {
  soul?: string;
  memory?: string;
  user?: string;
  customInstructions?: string;
}

export interface AssembledContext {
  systemPrompt: string;
  messages: ContextMessage[];
  workstation: WorkstationInfo;
}
