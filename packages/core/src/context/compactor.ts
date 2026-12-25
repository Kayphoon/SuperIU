import { handleSpillover } from '../spillover.js';
import type { ContextMessage, ToolResultItem } from './types.js';

/**
 * Tool output kept in full across the conversation, in UTF-8 bytes (about 3.5 per
 * token). Tools may return tens of KB each, so a message count alone no longer
 * bounds the context.
 */
const TOOL_OUTPUT_BUDGET_BYTES = 240_000;

export interface CompactorOptions {
  maxCharsPerToolResult?: number;
  spilloverDir?: string;
  maxRetainedMessages?: number;
  compactOldToolResultsThreshold?: number;
}

export class ContextCompactor {
  private maxCharsPerToolResult: number;
  private spilloverDir?: string;
  private maxRetainedMessages: number;
  private compactOldToolResultsThreshold: number;

  constructor(options: CompactorOptions = {}) {
    this.maxCharsPerToolResult = options.maxCharsPerToolResult ?? 2000;
    this.spilloverDir = options.spilloverDir;
    this.maxRetainedMessages = options.maxRetainedMessages ?? 60;
    this.compactOldToolResultsThreshold = options.compactOldToolResultsThreshold ?? 20;
  }

  public async compactToolResult(
    rawResult: unknown,
    overrideSpillDir?: string,
    maxChars = this.maxCharsPerToolResult
  ): Promise<{ text: string; spilled: boolean; filePath?: string }> {
    let strValue: string;
    if (typeof rawResult === 'string') {
      strValue = rawResult;
    } else if (rawResult === null || rawResult === undefined) {
      strValue = '';
    } else {
      try {
        strValue = JSON.stringify(rawResult, null, 2);
      } catch {
        strValue = String(rawResult);
      }
    }

    const spillDir = overrideSpillDir || this.spilloverDir;
    const spillResult = await handleSpillover(strValue, spillDir, maxChars);

    return {
      text: spillResult.content,
      spilled: spillResult.spilled,
      filePath: spillResult.filePath
    };
  }

  /**
   * First message whose tool results stay whole under {@link TOOL_OUTPUT_BUDGET_BYTES}.
   *
   * Going over drops the oldest down to half the budget, not just below it, so the
   * boundary moves rarely and the provider's prompt cache survives in between.
   */
  private budgetWindowStart(messages: ContextMessage[]): number {
    const sizes = messages.map((msg) =>
      (msg.toolResults ?? []).reduce(
        (total, { result }) =>
          total + Buffer.byteLength(typeof result === 'string' ? result : JSON.stringify(result) ?? ''),
        0
      )
    );
    let start = 0;
    let total = 0;
    sizes.forEach((size, idx) => {
      total += size;
      if (total <= TOOL_OUTPUT_BUDGET_BYTES) return;
      // The newest result always stays, whatever its size.
      while (start < idx && total > TOOL_OUTPUT_BUDGET_BYTES / 2) total -= sizes[start++];
    });
    return start;
  }

  public pruneHistory(messages: ContextMessage[]): ContextMessage[] {
    // Retain initial 2 messages (e.g. system/initial task prompt) and last N messages
    const recentWindowStart = Math.max(
      messages.length > this.compactOldToolResultsThreshold
        ? Math.max(2, messages.length - this.maxRetainedMessages)
        : 0,
      this.budgetWindowStart(messages)
    );
    if (recentWindowStart === 0) {
      return messages;
    }

    return messages.map((msg, idx) => {
      // Don't compact messages in the recent window or the very first messages
      if (idx < 2 || idx >= recentWindowStart) {
        return msg;
      }

      // In older middle messages, compact bulky tool results
      if (msg.role === 'tool' && msg.toolResults && msg.toolResults.length > 0) {
        const compactedResults: ToolResultItem[] = msg.toolResults.map((tr) => {
          const resStr = typeof tr.result === 'string' ? tr.result : JSON.stringify(tr.result);
          if (resStr && resStr.length > 300) {
            return {
              ...tr,
              result: `${resStr.slice(0, 150)}... [Omitted ${resStr.length - 150} chars of older step output]`
            };
          }
          return tr;
        });

        return {
          ...msg,
          toolResults: compactedResults
        };
      }

      return msg;
    });
  }
}
