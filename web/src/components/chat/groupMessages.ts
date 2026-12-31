import type { ChatMessage, ToolCallPart, ToolPart } from '../../api/types';

/**
 * Pure grouping helpers for consecutive read-only tool calls.
 *
 * The chat view renders one large ToolCard per tool message. Agents often run
 * a burst of read/search/list calls in a row; folding those bursts into a
 * single lightweight row keeps the prose visible while preserving access to
 * each individual tool card on demand.
 */

export type ReadOnlyToolCategory = 'read' | 'search' | 'list';

const READ_TOOLS = new Set([
  'read',
  'read_file',
  'readfile',
  'view',
  'view_file',
  'viewfile',
  'cat',
]);

const SEARCH_TOOLS = new Set([
  'glob',
  'grep',
  'rg',
  'search',
  'grep_search',
  'find',
  'find_by_name',
  'web_search',
  'websearch',
  'web_fetch',
  'webfetch',
  'fetch',
  'observe',
  'code_search',
  'codesearch',
  'search_files',
]);

const LIST_TOOLS = new Set(['list', 'list_dir', 'listdir', 'ls', 'list_files']);

function normalizeToolName(name: string): string {
  return name.trim().toLowerCase().replace(/[\s-]+/g, '_');
}

/**
 * Returns the read-only category for a tool name, or null when the tool is
 * not a known read-only/query tool.
 *
 * Deliberately allowlisted: unknown tools, shell/exec, and file mutations are
 * never folded so failures and side effects stay visible.
 */
export function readOnlyToolCategory(name: string): ReadOnlyToolCategory | null {
  if (!name) return null;
  const raw = name.trim();
  const normalized = normalizeToolName(raw);
  if (READ_TOOLS.has(normalized)) return 'read';
  if (SEARCH_TOOLS.has(normalized)) return 'search';
  if (LIST_TOOLS.has(normalized)) return 'list';

  // RPC fallback for harness tools carries the Chinese step title as the tool
  // name (e.g. "读 web/src/App.tsx", "搜索 pattern", "看网页"). Map only the
  // explicit read-only step prefixes; "改 …" and "运行 …" stay visible.
  if (raw === '读' || raw.startsWith('读 ')) return 'read';
  if (raw === '搜索' || raw.startsWith('搜索 ')) return 'search';
  if (raw === '看网页' || raw.startsWith('看网页 ')) return 'search';
  return null;
}

export function isReadOnlyToolName(name: string): boolean {
  return readOnlyToolCategory(name) !== null;
}

/** A tool can join a folded group only while it is a successful/active read-only call. */
export function isGroupableTool(tool: ToolPart): boolean {
  if (!tool) return false;
  if (!isReadOnlyToolName(tool.name)) return false;
  if (tool.status === 'error' || tool.status === 'pending_approval') return false;
  return true;
}

/**
 * A message can join a folded group only when it is an assistant message made
 * exclusively of groupable tool parts. Any text/thinking/progress/report part
 * or a write/shell/error tool breaks the run.
 */
export function isGroupableMessage(message: ChatMessage): boolean {
  if (!message || message.role !== 'assistant') return false;
  const parts = message.parts ?? [];
  if (parts.length === 0) return false;
  for (const part of parts) {
    if (part.type !== 'tool') return false;
    const tool = (part as ToolCallPart).tool;
    if (!tool || !isGroupableTool(tool)) return false;
  }
  return true;
}

export interface ToolGroupSummary {
  total: number;
  read: number;
  search: number;
  list: number;
  running: number;
  durationMs?: number;
}

export function summarizeToolGroup(tools: ToolPart[]): ToolGroupSummary {
  const summary: ToolGroupSummary = {
    total: tools.length,
    read: 0,
    search: 0,
    list: 0,
    running: 0,
  };
  let duration = 0;
  let hasDuration = false;
  for (const tool of tools) {
    const category = readOnlyToolCategory(tool.name);
    if (category === 'read') summary.read += 1;
    else if (category === 'search') summary.search += 1;
    else if (category === 'list') summary.list += 1;
    if (tool.status === 'running') summary.running += 1;
    if (typeof tool.durationMs === 'number' && Number.isFinite(tool.durationMs) && tool.durationMs > 0) {
      duration += tool.durationMs;
      hasDuration = true;
    }
  }
  if (hasDuration) summary.durationMs = duration;
  return summary;
}

export function formatToolGroupSummary(summary: ToolGroupSummary): string {
  const bits: string[] = [];
  if (summary.read > 0) bits.push(`读取 ${summary.read} 个文件`);
  if (summary.search > 0) bits.push(`搜索 ${summary.search} 次`);
  if (summary.list > 0) bits.push(`列出 ${summary.list} 个目录`);
  if (bits.length === 0) bits.push(`${summary.total} 个工具`);
  return bits.join(' · ');
}

export function formatDurationMs(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

export interface ToolGroupItem {
  type: 'tool-group';
  key: string;
  tools: ToolPart[];
  messageIndexes: number[];
  summary: ToolGroupSummary;
  firstCreatedAt?: string;
  lastCreatedAt?: string;
  hasRunning: boolean;
  isStreaming: boolean;
  isTrailing: boolean;
  defaultExpanded: boolean;
}

export interface MessageItem {
  type: 'message';
  key: string;
  message: ChatMessage;
  messageIndex: number;
}

export type MessageListItem = ToolGroupItem | MessageItem;

function localDayKey(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

function messageKey(message: ChatMessage, index: number): string {
  return message.id || `msg-${index}`;
}

function collectTools(message: ChatMessage): ToolPart[] {
  const tools: ToolPart[] = [];
  for (const part of message.parts ?? []) {
    if (part.type !== 'tool') continue;
    const tool = (part as ToolCallPart).tool;
    if (tool) tools.push(tool);
  }
  return tools;
}

/**
 * Group consecutive messages that consist solely of read-only tool calls.
 *
 * Runs shorter than two messages stay as regular messages (a lone Read keeps
 * its normal ToolCard). Any text/idle/tool of another kind/error or
 * pending-approval tool breaks the run, and day boundaries are never crossed
 * so day dividers stay accurate.
 */
export function groupMessages(messages: ChatMessage[]): MessageListItem[] {
  const items: MessageListItem[] = [];
  let i = 0;
  while (i < messages.length) {
    const start = i;
    const day = localDayKey(messages[i].createdAt);
    const run: number[] = [];
    while (
      i < messages.length &&
      localDayKey(messages[i].createdAt) === day &&
      isGroupableMessage(messages[i])
    ) {
      run.push(i);
      i += 1;
    }

    if (run.length >= 2) {
      const tools: ToolPart[] = [];
      for (const index of run) tools.push(...collectTools(messages[index]));
      const summary = summarizeToolGroup(tools);
      const first = messages[run[0]];
      const last = messages[run[run.length - 1]];
      const item: ToolGroupItem = {
        type: 'tool-group',
        key: `tool-group:${messageKey(first, run[0])}`,
        tools,
        messageIndexes: run,
        summary,
        firstCreatedAt: first.createdAt,
        lastCreatedAt: last.createdAt,
        hasRunning: summary.running > 0,
        isStreaming: run.some((index) => !!messages[index].streaming),
        isTrailing: false,
        defaultExpanded: false,
      };
      items.push(item);
    } else if (run.length === 1) {
      const index = run[0];
      items.push({
        type: 'message',
        key: messageKey(messages[index], index),
        message: messages[index],
        messageIndex: index,
      });
    } else {
      // Current message is not groupable: emit it and advance.
      items.push({
        type: 'message',
        key: messageKey(messages[start], start),
        message: messages[start],
        messageIndex: start,
      });
      i = start + 1;
    }
  }

  // Only the trailing group that is still running/streaming (no subsequent
  // content yet) opens by default; finished groups collapse. ToolGroupRow
  // remembers explicit user toggles across these default changes.
  for (let idx = 0; idx < items.length; idx += 1) {
    const item = items[idx];
    if (item.type !== 'tool-group') continue;
    item.isTrailing = idx === items.length - 1;
    item.defaultExpanded = item.isTrailing && (item.hasRunning || item.isStreaming);
  }

  return items;
}

export default groupMessages;
