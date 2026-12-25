import * as path from 'node:path';
import type { PermissionGate } from '../review/types.js';
import { createAskTool } from './ask.js';
import { createBashTool, type BashToolOptions } from './bash.js';
import { createEditFileTool, createReadFileTool, createWriteFileTool } from './fs.js';
import { BackgroundJobs, createWaitTool } from './jobs.js';
import { createLspTool, LanguageServers } from './lsp.js';
import { createGlobTool, createGrepTool } from './search.js';
import { createTodoTool } from './todo.js';
import { createWebSearchTool } from './web-search.js';

export * from './ask.js';
export * from './bash.js';
export * from './fs.js';
export * from './browser.js';
export * from './jobs.js';
export * from './lsp.js';
export * from './search.js';
export type { FsToolOptions } from './shared.js';
export * from './todo.js';
export * from './web-search.js';

/** Tools that belong to the conversation with the user, so a subagent never gets them. */
export const MAIN_SESSION_TOOLS: readonly string[] = ['subagent', 'ask', 'todo'];

export interface ToolCollectionOptions extends BashToolOptions {
  languageServers?: LanguageServers;
  /** Channel to the user. Without one there is no `ask` tool. */
  getPermissionGate?: () => PermissionGate | undefined;
}

export function createTools(options: ToolCollectionOptions = {}) {
  const {
    jobs = new BackgroundJobs({
      workspaceDir: path.resolve(options.workspaceDir ?? process.cwd()),
      spilloverDir: options.spilloverDir
    }),
    languageServers = new LanguageServers(),
    getPermissionGate
  } = options;
  return {
    bash: createBashTool({ ...options, jobs }),
    wait: createWaitTool({ jobs, getSignal: options.getSignal }),
    read_file: createReadFileTool(options),
    write_file: createWriteFileTool(options),
    edit_file: createEditFileTool(options),
    grep: createGrepTool(options),
    glob: createGlobTool(options),
    lsp: createLspTool({ ...options, languageServers }),
    web_search: createWebSearchTool(options),
    todo: createTodoTool(),
    ...(getPermissionGate ? { ask: createAskTool(getPermissionGate) } : {})
  };
}
