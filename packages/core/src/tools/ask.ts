import { tool } from 'ai';
import { z } from 'zod';
import type { PermissionGate } from '../review/types.js';
import { withResultLimit } from '../spillover.js';

/**
 * Ask the user something in the middle of a turn.
 *
 * The question travels over the approval channel, so every shell that can show an
 * approval card can show it, and stopping the turn dismisses it the same way.
 * Automatic approval never answers it: that is decided before this tool runs.
 */
export function createAskTool(getGate: () => PermissionGate | undefined) {
  return withResultLimit(
    tool({
      description:
        'Ask the user one question and wait for the answer. Use it when the choice is theirs and changes what you do next. ' +
        'Do not ask for what you can look up, or for permission to run a tool.',
      parameters: z.object({
        question: z.string().min(1).describe('One complete question'),
        options: z
          .array(z.string().min(1))
          .max(6)
          .optional()
          .describe('Answers to pick from, the recommended one first. The user can always type another.')
      }),
      execute: async (args, { toolCallId }) => {
        const gate = getGate();
        if (!gate) throw new Error('No one can answer here. Ask in your reply instead.');
        const verdict = await gate(
          { id: toolCallId, name: 'ask', args },
          { decision: 'ask_user', riskLevel: 'safe', reason: args.question, reviewedBy: 'rule' }
        );
        const { approved, answer } = typeof verdict === 'boolean' ? { approved: verdict, answer: '' } : verdict;
        if (!approved) return 'The user dismissed the question without answering. Do not ask it again.';
        // An older client only knows how to approve.
        return answer?.trim() ? `The user answered: ${answer.trim()}` : 'The user agreed, but gave no answer in words.';
      }
    }),
    12_000
  );
}
