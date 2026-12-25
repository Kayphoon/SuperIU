import { tool } from 'ai';
import { z } from 'zod';
import { handleSpillover, withResultLimit } from '../spillover.js';
import { BackgroundJobs, describeJob } from './jobs.js';
import { intent, requireLocal, resolveContext, type FsToolOptions } from './shared.js';

export interface BashToolOptions extends FsToolOptions {
  /** Owner of commands started with `background`. Share it with the `wait` tool. */
  jobs?: BackgroundJobs;
}

const DEFAULT_TIMEOUT_SECONDS = 300;
export const MAX_TIMEOUT_SECONDS = 3600;
const MAX_OUTPUT_CHARS = 30_000;

export async function executeBashCommand(
  command: string,
  options: BashToolOptions = {},
  timeoutSeconds = DEFAULT_TIMEOUT_SECONDS
): Promise<string> {
  const context = resolveContext(options);
  const signal = options.getSignal?.();
  const spilloverDir = options.spilloverDir ?? context.spilloverDir;

  const result = await context.executeCommand({
    command,
    signal,
    timeoutMs: timeoutSeconds * 1000
  });

  const stdout = result.stdout ? result.stdout.trim() : '';
  const stderr = result.stderr ? result.stderr.trim() : '';

  let combined = '';
  if (stdout && stderr) {
    combined = `${stdout}\n--- stderr ---\n${stderr}`;
  } else {
    combined = stdout || stderr || '(no output)';
  }

  const spillResult = await handleSpillover(combined, spilloverDir, MAX_OUTPUT_CHARS);

  if (result.isCanceled || (signal && signal.aborted)) {
    return `[Process aborted by user/signal]\n${spillResult.content}`;
  }

  if (result.timedOut) {
    return (
      `[Process timed out after ${timeoutSeconds} seconds and was stopped. ` +
      `Set a longer timeout, or run it in the background.]\n${spillResult.content}`
    );
  }

  if (result.exitCode !== 0 && result.exitCode !== undefined) {
    return `[Process exited with code ${result.exitCode}]\n${spillResult.content}`;
  }

  return spillResult.content;
}

export function createBashTool(options: BashToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Execute a shell command in the workspace directory. Prefer grep, glob, read_file and edit_file for searching, reading and changing files. ' +
        'Set background for dev servers and long builds, then use wait to read their output or stop them.',
      parameters: z.object({
        description: intent,
        command: z.string().describe('The shell command to execute'),
        timeout: z
          .number()
          .min(1)
          .max(MAX_TIMEOUT_SECONDS)
          .optional()
          .describe(
            `Seconds before the command is stopped (default ${DEFAULT_TIMEOUT_SECONDS}, max ${MAX_TIMEOUT_SECONDS}). Ignored in the background.`
          ),
        background: z
          .boolean()
          .optional()
          .describe('Return at once and keep the command running. Do not add & to the command.')
      }),
      execute: async ({ command, timeout, background }) => {
        if (!background) return executeBashCommand(command, options, timeout);
        requireLocal(options, 'A background command');
        if (!options.jobs) throw new Error('Background commands are not available here.');
        const job = await options.jobs.start(command);
        return `${describeJob(job)}\nCall wait with job_id "${job.id}" for its output.`;
      }
    }),
    // Leaves room for the status line above output already trimmed to its own limit.
    MAX_OUTPUT_CHARS + 1000
  );
}
