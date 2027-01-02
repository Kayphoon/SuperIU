import type { ChatMessage, ContentPart, ToolCallPart, ToolPart } from '../../api/types';

/**
 * Pure grouping helpers for consecutive read-only tool calls.
 *
 * Agents often run a burst of read/search/list calls in a row. Consecutive
 * pure-tool messages fold into one standalone row, and a run of two or more
 * read-only tool parts inside a mixed assistant message (for example a
 * thinking block followed by two parallel Read calls) folds into a row at
 * that exact point in the message while every surrounding part stays visible.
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

/** A pure tool message can join the cross-message fold only when every part is groupable. */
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

function groupableToolOfPart(part: ContentPart | undefined): ToolPart | null {
  if (!part || part.type !== 'tool') return null;
  const tool = (part as ToolCallPart).tool;
  if (!tool || !isGroupableTool(tool)) return null;
  return tool;
}

export interface ToolGroupSummary {
  total: number;
  /** Real Read calls in the group. Never deduplicated. */
  read: number;
  /** Distinct file paths across those Read calls. */
  readFiles: number;
  search: number;
  list: number;
  running: number;
  durationMs?: number;
}

function cleanPath(value: unknown): string {
  if (typeof value !== 'string') return '';
  const s = value.trim();
  if (!s) return '';
  return s.replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/{2,}/g, '/');
}

function pathFromRecord(rec: Record<string, unknown>): string {
  for (const key of ['file_path', 'filePath', 'path', 'AbsolutePath', 'TargetFile', 'file', 'filename']) {
    const p = cleanPath(rec[key]);
    if (p) return p;
  }
  return '';
}

function parseMaybeJSON(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  const s = value.trim();
  if (!s) return value;
  if ((s.startsWith('{') && s.endsWith('}')) || (s.startsWith('"') && s.endsWith('"'))) {
    try {
      return JSON.parse(s);
    } catch {
      return value;
    }
  }
  return value;
}

/** Best-effort path identity for a Read call; used only for the distinct-file count. */
export function readToolPath(tool: ToolPart): string {
  const direct = cleanPath(tool.filePath);
  if (direct) return direct;

  for (const candidate of [tool.input, tool.argsPreview]) {
    const parsed = parseMaybeJSON(candidate);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const p = pathFromRecord(parsed as Record<string, unknown>);
      if (p) return p;
    } else if (typeof parsed === 'string') {
      const s = cleanPath(parsed);
      if (s && !s.includes('\n') && !s.startsWith('{') && s.length <= 400) return s;
    }
  }

  const summary = (tool.summary ?? '').trim();
  if (summary) {
    const sep = summary.indexOf(' · ');
    if (sep >= 0) return cleanPath(summary.slice(sep + 3));
    if (summary.startsWith('读 ')) return cleanPath(summary.slice(2));
    if (summary.startsWith('Read ')) return cleanPath(summary.slice(5));
  }
  return '';
}

export function summarizeToolGroup(tools: ToolPart[]): ToolGroupSummary {
  const summary: ToolGroupSummary = {
    total: tools.length,
    read: 0,
    readFiles: 0,
    search: 0,
    list: 0,
    running: 0,
  };
  const readPaths = new Set<string>();
  let duration = 0;
  let hasDuration = false;
  for (const tool of tools) {
    const category = readOnlyToolCategory(tool.name);
    if (category === 'read') {
      summary.read += 1;
      const path = readToolPath(tool);
      if (path) readPaths.add(path);
    } else if (category === 'search') {
      summary.search += 1;
    } else if (category === 'list') {
      summary.list += 1;
    }
    if (tool.status === 'running') summary.running += 1;
    if (typeof tool.durationMs === 'number' && Number.isFinite(tool.durationMs) && tool.durationMs > 0) {
      duration += tool.durationMs;
      hasDuration = true;
    }
  }
  summary.readFiles = readPaths.size;
  if (hasDuration) summary.durationMs = duration;
  return summary;
}

export function formatToolGroupSummary(summary: ToolGroupSummary): string {
  const bits: string[] = [];
  if (summary.read > 0) {
    if (summary.readFiles > 0 && summary.readFiles === summary.read) {
      bits.push(`读取 ${summary.read} 个文件`);
    } else if (summary.readFiles > 0) {
      bits.push(`读取 ${summary.read} 次 · ${summary.readFiles} 个文件`);
    } else {
      bits.push(`读取 ${summary.read} 次`);
    }
  }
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

export interface MessagePartGroup {
  /** First part index (inclusive) of the folded run inside the message. */
  startIndex: number;
  /** End part index (exclusive) of the folded run inside the message. */
  endIndex: number;
  group: ToolGroupItem;
}

export interface MessageItem {
  type: 'message';
  key: string;
  message: ChatMessage;
  messageIndex: number;
  /** Runs inside this mixed message rendered in place of their individual ToolCards. */
  partGroups?: MessagePartGroup[];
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
    const tool = groupableToolOfPart(part);
    if (tool) tools.push(tool);
  }
  return tools;
}

function makeGroupItem(
  tools: ToolPart[],
  messageIndexes: number[],
  messages: ChatMessage[],
  key: string,
): ToolGroupItem {
  const summary = summarizeToolGroup(tools);
  const first = messages[messageIndexes[0]];
  const last = messages[messageIndexes[messageIndexes.length - 1]];
  return {
    type: 'tool-group',
    key,
    tools,
    messageIndexes,
    summary,
    firstCreatedAt: first?.createdAt,
    lastCreatedAt: last?.createdAt,
    hasRunning: summary.running > 0,
    isStreaming: messageIndexes.some((index) => !!messages[index]?.streaming),
    isTrailing: false,
    defaultExpanded: false,
  };
}

interface PartRunDescriptor {
  startIndex: number;
  endIndex: number;
  tools: ToolPart[];
  messageIndexes: number[];
}

function collectMixedPartGroups(
  message: ChatMessage,
  messageIndex: number,
  messages: ChatMessage[],
): { groups: MessagePartGroup[]; nextIndex: number } {
  const parts = message.parts ?? [];
  const runs: PartRunDescriptor[] = [];
  let i = 0;
  while (i < parts.length) {
    const tool = groupableToolOfPart(parts[i]);
    if (!tool) {
      i += 1;
      continue;
    }
    let j = i + 1;
    const tools: ToolPart[] = [tool];
    while (j < parts.length) {
      const next = groupableToolOfPart(parts[j]);
      if (!next) break;
      tools.push(next);
      j += 1;
    }
    runs.push({ startIndex: i, endIndex: j, tools, messageIndexes: [messageIndex] });
    i = j;
  }

  let nextIndex = messageIndex + 1;
  const lastRun = runs[runs.length - 1];
  if (lastRun && lastRun.endIndex >= parts.length) {
    const day = localDayKey(message.createdAt);
    if (day !== '') {
      let k = messageIndex + 1;
      while (
        k < messages.length &&
        localDayKey(messages[k].createdAt) === day &&
        isGroupableMessage(messages[k])
      ) {
        lastRun.tools.push(...collectTools(messages[k]));
        lastRun.messageIndexes.push(k);
        k += 1;
      }
      if (k > messageIndex + 1) nextIndex = k;
      else lastRun.messageIndexes = [messageIndex];
    }
  }

  const groups: MessagePartGroup[] = [];
  for (const run of runs) {
    if (run.tools.length < 2) continue;
    const key = `tool-group:${messageKey(message, messageIndex)}:${run.startIndex}`;
    const group = makeGroupItem(run.tools, run.messageIndexes, messages, key);
    groups.push({ startIndex: run.startIndex, endIndex: run.endIndex, group });
  }
  return { groups, nextIndex };
}

/**
 * Group consecutive read-only tool calls in two shapes:
 *
 * 1. Consecutive pure-tool assistant messages (same day) become one standalone
 *    group item (the original serial behavior).
 * 2. Consecutive read-only tool parts inside a mixed assistant message become
 *    one part group rendered in place; text/thinking/other tools/errors/
 *    approval cards stay untouched and in order.
 *
 * A lone tool never folds. Same-path reads stay separate ToolCards; only the
 * summary counts distinguish real Read calls from distinct file paths.
 */
export function groupMessages(messages: ChatMessage[]): MessageListItem[] {
  const items: MessageListItem[] = [];
  let i = 0;
  while (i < messages.length) {
    const message = messages[i];
    const day = localDayKey(message.createdAt);

    if (isGroupableMessage(message)) {
      const run: number[] = [];
      let j = i;
      while (
        j < messages.length &&
        localDayKey(messages[j].createdAt) === day &&
        isGroupableMessage(messages[j])
      ) {
        run.push(j);
        j += 1;
      }
      const tools: ToolPart[] = [];
      for (const index of run) tools.push(...collectTools(messages[index]));
      if (tools.length >= 2) {
        const first = messages[run[0]];
        const key = `tool-group:${messageKey(first, run[0])}:0`;
        items.push(makeGroupItem(tools, run, messages, key));
      } else {
        for (const index of run) {
          items.push({
            type: 'message',
            key: messageKey(messages[index], index),
            message: messages[index],
            messageIndex: index,
          });
        }
      }
      i = j;
      continue;
    }

    if (message.role === 'assistant' && (message.parts?.length ?? 0) > 0) {
      const { groups: partGroups, nextIndex } = collectMixedPartGroups(message, i, messages);
      items.push({
        type: 'message',
        key: messageKey(message, i),
        message,
        messageIndex: i,
        partGroups: partGroups.length > 0 ? partGroups : undefined,
      });
      i = nextIndex;
      continue;
    }

    items.push({
      type: 'message',
      key: messageKey(message, i),
      message,
      messageIndex: i,
    });
    i += 1;
  }

  // Only a trailing group still running/streaming (no later content) opens by
  // default. ToolGroupRow keeps explicit user toggles across default changes.
  const allGroups: ToolGroupItem[] = [];
  for (const item of items) {
    if (item.type === 'tool-group') {
      allGroups.push(item);
    } else if (item.partGroups) {
      for (const pg of item.partGroups) allGroups.push(pg.group);
    }
  }
  for (const group of allGroups) {
    group.isTrailing = false;
    group.defaultExpanded = false;
  }
  const last = items[items.length - 1];
  let trailing: ToolGroupItem | null = null;
  if (last?.type === 'tool-group') {
    trailing = last;
  } else if (last?.type === 'message' && last.partGroups && last.partGroups.length > 0) {
    const lastGroup = last.partGroups[last.partGroups.length - 1];
    const partCount = last.message.parts?.length ?? 0;
    if (lastGroup.endIndex >= partCount) trailing = lastGroup.group;
  }
  if (trailing) {
    trailing.isTrailing = true;
    trailing.defaultExpanded = trailing.hasRunning || trailing.isStreaming;
  }

  return items;
}

export default groupMessages;
