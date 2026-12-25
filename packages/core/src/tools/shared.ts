import { z } from 'zod';
import { LocalExecutionContext } from '../execution/local.js';
import type { ExecutionContext } from '../execution/types.js';

export interface FsToolOptions {
  workspaceDir?: string;
  spilloverDir?: string;
  getSignal?: () => AbortSignal | undefined;
  /** Optional execution context. Falls back to a local context when omitted. */
  context?: ExecutionContext;
}

export function resolveContext(options: FsToolOptions): ExecutionContext {
  return (
    options.context ??
    new LocalExecutionContext({
      workspaceDir: options.workspaceDir,
      spilloverDir: options.spilloverDir
    })
  );
}

/** The local context, for tools whose work cannot be sent to a desktop over RPC. */
export function requireLocal(options: FsToolOptions, name: string): LocalExecutionContext {
  const context = resolveContext(options);
  if (!(context instanceof LocalExecutionContext)) {
    throw new Error(`${name} is not available on a remote device. Use bash instead.`);
  }
  return context;
}

/** The short intent every tool call carries for display. */
export const intent = z
  .string()
  .optional()
  .describe(
    'Extremely brief 3-6 word / under 12 character intent (e.g. "Check vite config", "查看路由定义"). Never write long sentences.'
  );
