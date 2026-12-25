import { tool } from 'ai';
import { z } from 'zod';
import { withResultLimit } from '../spillover.js';

const MARKS = { pending: '[ ]', in_progress: '[>]', completed: '[x]', cancelled: '[-]' } as const;

/**
 * The model's working plan. Each call carries the whole list, so the session log
 * already holds the current one and nothing else has to store it.
 */
export function createTodoTool() {
  return withResultLimit(
    tool({
      description:
        'Keep a visible to-do list for work with three or more steps, or several requests at once. Send the whole list each time; it replaces the last one. ' +
        'Mark an item in_progress when you start it and completed as soon as it is done. Skip this for a single simple step.',
      parameters: z.object({
        todos: z
          .array(
            z.object({
              content: z.string().min(1).describe('The step, in a few words'),
              status: z.enum(['pending', 'in_progress', 'completed', 'cancelled'])
            })
          )
          .max(100)
      }),
      execute: async ({ todos }) => {
        if (!todos.length) return 'To-do list cleared.';
        const done = todos.filter(({ status }) => status === 'completed').length;
        return [
          `${done}/${todos.length} completed`,
          ...todos.map(({ content, status }) => `${MARKS[status]} ${content}`)
        ].join('\n');
      }
    }),
    20_000
  );
}
