import * as React from 'react';
import type {
  ApiBridge,
  ChatMessage,
  InboxItem,
  Project,
  PushEvent,
  ToolPart,
  WorkerThread,
} from '../../api/types';
import { mergeChatMessages } from '../chat/messageMerge';
import { resolveBridge } from './AgentIcon';

export type LiveTone = 'active' | 'waiting' | 'failed' | 'done' | 'idle';

export type LiveKind =
  | 'approval'
  | 'needs_input'
  | 'failed'
  | 'reading'
  | 'editing'
  | 'testing'
  | 'running'
  | 'done'
  | 'idle'
  | 'unknown';

export interface LiveStatus {
  kind: LiveKind;
  label: string;
  detail?: string;
  tone: LiveTone;
  animated: boolean;
}

export interface ConversationSignals {
  messages: ChatMessage[];
  streaming: boolean;
}

export interface LiveStatusInput {
  projectId: string;
  /** Empty / undefined means the project's main conversation. */
  threadId?: string;
  thread?: WorkerThread;
  project?: Project;
  inbox?: InboxItem[];
  signals?: ConversationSignals;
}

const MAX_LIVE_MESSAGES = 40;

function normalizeThreadId(threadId?: string): string {
  return threadId && threadId.trim() !== '' ? threadId.trim() : '';
}

function convKey(projectId: string, threadId?: string): string {
  return `${projectId}\u0000${normalizeThreadId(threadId)}`;
}

function findLastUserIndex(messages: ChatMessage[]): number {
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i].role === 'user') return i;
  }
  return -1;
}

function bounded(value: string, max: number): string {
  const chars = Array.from(value);
  return chars.length > max ? chars.slice(0, max).join('') : value;
}

/* ------------------------------------------------------------------ */
/* Store: one subscription per bridge, no per-thread polling.          */
/* ------------------------------------------------------------------ */

class LiveStatusStore {
  private convs = new Map<string, ConversationSignals>();
  private listeners = new Set<() => void>();
  private version = 0;
  private attached = false;
  private hidden = false;
  private offEvent?: () => void;
  private onVisibility?: () => void;
  private onOnline?: () => void;
  private onOffline?: () => void;

  constructor(private readonly bridge?: ApiBridge) {}

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    this.attach();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.detach();
    };
  };

  getVersion = (): number => this.version;

  getSignals(projectId: string, threadId?: string): ConversationSignals | undefined {
    return this.convs.get(convKey(projectId, threadId));
  }

  /** Drop stale tool signals once the authoritative base status leaves working. */
  drop(projectId: string, threadId?: string): void {
    if (this.convs.delete(convKey(projectId, threadId))) this.bump();
  }

  private bump() {
    this.version += 1;
    for (const listener of Array.from(this.listeners)) {
      try {
        listener();
      } catch {
        /* a broken subscriber must not stop the others */
      }
    }
  }

  private attach() {
    if (this.attached) return;
    this.attached = true;
    if (typeof document !== 'undefined') {
      this.hidden = document.hidden;
      this.syncHiddenAttribute();
      this.onVisibility = () => {
        const wasHidden = this.hidden;
        this.hidden = document.hidden;
        this.syncHiddenAttribute();
        // Paused in the background; on return drop stale tool signals and let
        // the panels resync bootstrap from their own visibility handlers.
        if (!this.hidden && wasHidden) this.clearSignals();
      };
      document.addEventListener('visibilitychange', this.onVisibility);
    }
    if (typeof window !== 'undefined') {
      this.onOnline = () => this.clearSignals();
      this.onOffline = () => this.clearSignals();
      window.addEventListener('online', this.onOnline);
      window.addEventListener('offline', this.onOffline);
    }
    if (this.bridge) {
      this.offEvent = this.bridge.onEvent((ev) => this.handleEvent(ev));
    }
  }

  private detach() {
    if (!this.attached) return;
    this.attached = false;
    this.offEvent?.();
    this.offEvent = undefined;
    if (typeof document !== 'undefined' && this.onVisibility) {
      document.removeEventListener('visibilitychange', this.onVisibility);
    }
    if (typeof window !== 'undefined') {
      if (this.onOnline) window.removeEventListener('online', this.onOnline);
      if (this.onOffline) window.removeEventListener('offline', this.onOffline);
    }
    this.onVisibility = undefined;
    this.onOnline = undefined;
    this.onOffline = undefined;
    if (typeof document !== 'undefined') {
      delete document.documentElement.dataset.siuHidden;
    }
  }

  private syncHiddenAttribute() {
    if (typeof document === 'undefined') return;
    if (this.hidden) document.documentElement.dataset.siuHidden = 'true';
    else delete document.documentElement.dataset.siuHidden;
  }

  private clearSignals() {
    if (this.convs.size === 0) return;
    this.convs.clear();
    this.bump();
  }

  private handleEvent(ev: PushEvent) {
    if (this.hidden) return; // paused while the page is in the background
    if (ev.type !== 'messages') return;
    const key = convKey(ev.projectId, ev.threadId);
    if (!ev.streaming) {
      // Interrupt, finished turn or reconnect snapshot: drop stale tool state.
      if (this.convs.delete(key)) this.bump();
      return;
    }
    const incoming = ev.messages ?? [];
    if (incoming.length === 0) return;
    const prev = this.convs.get(key)?.messages ?? [];
    let next = mergeChatMessages(prev, incoming);
    // Tool calls before the latest user message belong to a previous turn and
    // must not resurface as the active step after a retry/recovery.
    const lastUser = findLastUserIndex(next);
    if (lastUser > 0) next = next.slice(lastUser);
    if (next.length > MAX_LIVE_MESSAGES) next = next.slice(next.length - MAX_LIVE_MESSAGES);
    this.convs.set(key, { messages: next, streaming: true });
    this.bump();
  }
}

const stores = new WeakMap<ApiBridge, LiveStatusStore>();

function storeFor(bridge: ApiBridge): LiveStatusStore {
  let store = stores.get(bridge);
  if (!store) {
    store = new LiveStatusStore(bridge);
    stores.set(bridge, store);
  }
  return store;
}

const noopSubscribe = () => () => undefined;

/**
 * Shared live-status store for Sidebar and the feature tree. Both components
 * subscribe to the same bridge push subscription; nothing polls per thread.
 */
export function useLiveStatus(bridge?: ApiBridge): LiveStatusStore | null {
  const resolved = resolveBridge(bridge) ?? null;
  const store = resolved ? storeFor(resolved) : null;
  React.useSyncExternalStore(
    store ? store.subscribe : noopSubscribe,
    () => (store ? store.getVersion() : 0),
    () => (store ? store.getVersion() : 0),
  );
  return store;
}

/* ------------------------------------------------------------------ */
/* Pure status derivation                                              */
/* ------------------------------------------------------------------ */

function isAskToolName(rawName: string): boolean {
  const trimmed = rawName.trim();
  if (!trimmed) return false;
  if (/^提问(?:\s|$)/.test(trimmed)) return true;
  const name = trimmed.toLowerCase().split(' · ')[0].trim();
  return /^(askuserquestion|ask_question|ask_user_question|ask)$/.test(name);
}

function isReadToolName(rawName: string): boolean {
  const trimmed = rawName.trim();
  if (/^(读文件|读)(?:\s|$)/.test(trimmed)) return true;
  const name = trimmed.toLowerCase().split(' · ')[0].trim();
  return /^(read|view|view_file|read_file|cat|notebookread)$/.test(name);
}

function isEditToolName(rawName: string): boolean {
  const trimmed = rawName.trim();
  if (/^(改文件|修改|改)(?:\s|$)/.test(trimmed)) return true;
  const name = trimmed.toLowerCase().split(' · ')[0].trim();
  return /^(edit|multiedit|write|write_file|write_to_file|replace_file_content|edit_file|apply_patch|notebookedit|patch)$/.test(
    name,
  );
}

function isShellToolName(rawName: string): boolean {
  const trimmed = rawName.trim();
  if (/^(运行|执行)(?:\s|$)/.test(trimmed)) return true;
  const name = trimmed.toLowerCase().split(' · ')[0].trim();
  return /^(bash|shell|exec|exec_command|run|run_command|local_shell_call|shell_command)$/.test(name);
}

function isTestCommand(raw: string): boolean {
  const s = raw.toLowerCase();
  if (!s.trim()) return false;
  return (
    /(^|[^a-z])(test|tests|pytest|vitest|jest|mocha|rspec|tsc|typecheck|lint|vet)([^a-z]|$)/.test(s) ||
    s.includes('go test') ||
    s.includes('npm test') ||
    s.includes('pnpm test') ||
    s.includes('yarn test')
  );
}

function safeFileBase(raw: string): string | undefined {
  const clean = raw.trim().replace(/^["']|["']$/g, '');
  if (!clean || /[\n\r{}"\\]/.test(clean)) return undefined;
  const parts = clean.split(/[\\/]+/).filter(Boolean);
  const base = parts[parts.length - 1] || '';
  if (!base || !/^[\w.@+-]+$/.test(base)) return undefined;
  return bounded(base, 32);
}

function safeFileDetail(tool: ToolPart): string | undefined {
  if (tool.filePath) return safeFileBase(tool.filePath);
  const rawName = (tool.name || '').trim();
  // Step text written by superiud: "读 file", "改 file", "改文件", "修改 file".
  const stepMatch = rawName.match(/^(?:读文件|读|改文件|修改|改)(?:\s+(.+))?$/);
  if (stepMatch && stepMatch[1]) {
    const candidate = stepMatch[1].replace(/\s*\(\+\d+\s+-\d+\)\s*$/, '').trim();
    return safeFileBase(candidate);
  }
  const summary = (tool.summary || '').trim();
  if (!summary || /[\n\r{}"\\]/.test(summary)) return undefined;
  let candidate = summary;
  const dot = candidate.indexOf(' · ');
  if (dot > 0) candidate = candidate.slice(dot + 3);
  candidate = candidate.replace(/\s*\(\+\d+\s+-\d+\)\s*$/, '').trim();
  if (!candidate || /\s/.test(candidate)) return undefined;
  if (!/^[\w./@+-]+$/.test(candidate)) return undefined;
  return safeFileBase(candidate);
}

function commandTextForTool(tool: ToolPart): string {
  const rawName = (tool.name || '').trim();
  const zh = rawName.match(/^(?:运行|执行)\s+(.+)$/);
  if (zh) return zh[1];
  const summary = (tool.summary || '').trim();
  let raw = summary || rawName;
  const dot = raw.indexOf(' · ');
  if (dot > 0 && /^[A-Za-z][\w -]*$/.test(raw.slice(0, dot))) raw = raw.slice(dot + 3);
  return raw.replace(/^(?:运行|执行)\s+/, '');
}

/**
 * Bounded, readable test name. Flags, assignments and secret-looking tokens
 * are dropped so raw arguments never reach the rail.
 */
function safeTestName(raw: string): string | undefined {
  if (!raw || /[\n\r{}"\\]/.test(raw)) return undefined;
  const segments = raw.split(/&&|\|\||;/);
  const last = segments[segments.length - 1] || '';
  const tokens = last.trim().split(/\s+/).filter(Boolean);
  const safe: string[] = [];
  for (const token of tokens) {
    if (token.startsWith('-') || token.includes('=')) continue;
    if (/(token|secret|passw|api[_-]?key|auth|cookie|credential|bearer)/i.test(token)) continue;
    if (token.includes('@') || token.includes(':')) continue;
    if (!/^[\w./+-]+$/.test(token)) continue;
    if (token.length > 32) continue;
    safe.push(token);
    if (safe.length >= 3) break;
  }
  if (safe.length === 0) return undefined;
  return bounded(safe.join(' '), 36);
}

function classifyTool(tool: ToolPart): { kind: LiveKind; detail?: string } {
  const rawName = (tool.name || '').trim();
  if (isAskToolName(rawName)) return { kind: 'needs_input' };
  if (isReadToolName(rawName)) return { kind: 'reading', detail: safeFileDetail(tool) };
  if (isEditToolName(rawName)) return { kind: 'editing', detail: safeFileDetail(tool) };
  if (isShellToolName(rawName)) {
    const command = commandTextForTool(tool);
    if (isTestCommand(`${rawName} ${command}`)) {
      return { kind: 'testing', detail: safeTestName(command) };
    }
    // Non-test commands never expose their arguments in the rail.
    return { kind: 'running' };
  }
  return { kind: 'running' };
}

function active(kind: LiveKind, label: string, detail?: string): LiveStatus {
  return { kind, label, detail, tone: 'active', animated: true };
}

function waitingInput(): LiveStatus {
  return { kind: 'needs_input', label: '待输入', tone: 'waiting', animated: false };
}

function parseStepNote(note?: string): LiveStatus | undefined {
  const raw = (note || '').trim();
  if (!raw || /[\n\r{}"\\]/.test(raw)) return undefined;
  if (isAskToolName(raw) || /^提问(?:\s|$)/.test(raw)) return waitingInput();
  if (isReadToolName(raw)) {
    const match = raw.match(/^(?:读文件|读)(?:\s+(.*))?$/);
    return active('reading', '正在阅读文件', match?.[1]?.trim() ? safeFileBase(match[1]) : undefined);
  }
  if (isEditToolName(raw)) {
    const match = raw.match(/^(?:改文件|修改|改)(?:\s+(.*))?$/);
    return active('editing', '正在修改代码', match?.[1]?.trim() ? safeFileBase(match[1]) : undefined);
  }
  if (isShellToolName(raw)) {
    const command = raw.replace(/^(?:运行|执行)\s*/, '');
    if (isTestCommand(command)) return active('testing', '运行测试', safeTestName(command));
    return active('running', '运行中');
  }
  if (/^(搜索|看网页|派子代理|更新步骤)(?:\s|$)/.test(raw)) {
    return active('running', '运行中');
  }
  return undefined;
}

function inboxForThread(inbox: InboxItem[] | undefined, projectId: string, threadId?: string): InboxItem[] {
  if (!inbox || inbox.length === 0) return [];
  const tid = normalizeThreadId(threadId);
  return inbox.filter((item) => {
    if (item.projectId !== projectId) return false;
    const itemThread = normalizeThreadId(item.threadId);
    // Main chat uses the canonical empty thread id; legacy payloads may carry
    // the project id. Worker identity must match exactly.
    if (tid) return itemThread === tid;
    return itemThread === '' || itemThread === projectId;
  });
}

function baseStatusOf(input: LiveStatusInput): string {
  if (normalizeThreadId(input.threadId)) return input.thread?.status ?? 'unknown';
  if (!input.project) return 'unknown';
  return input.project.leadStatus ?? 'idle';
}

function currentTurnMessages(signals?: ConversationSignals): ChatMessage[] {
  const messages = signals?.messages ?? [];
  if (messages.length === 0) return [];
  const lastUser = findLastUserIndex(messages);
  return lastUser >= 0 ? messages.slice(lastUser) : messages;
}

function scanTurn(messages: ChatMessage[], threadId?: string) {
  let latestTool: ToolPart | undefined;
  let pendingApproval: ToolPart | undefined;
  let reportFailed = false;
  const tid = normalizeThreadId(threadId);
  for (const message of messages) {
    for (const part of message.parts ?? []) {
      if (part.type === 'tool' && part.tool) {
        latestTool = part.tool;
        if (part.tool.status === 'pending_approval') pendingApproval = part.tool;
      } else if (part.type === 'report') {
        // Reports live in the main conversation and refer to worker threads.
        const reportThread = normalizeThreadId(part.threadId);
        if (part.status === 'failed' && reportThread === tid) reportFailed = true;
      }
    }
  }
  return { latestTool, pendingApproval, reportFailed };
}

export function computeLiveStatus(input: LiveStatusInput): LiveStatus {
  const base = baseStatusOf(input);
  const inboxItems = inboxForThread(input.inbox, input.projectId, input.threadId);
  const approvalInbox = inboxItems.some((i) => i.kind === 'approval' || i.kind === 'permission');
  const needsInbox = inboxItems.some((i) => i.kind === 'question' || i.kind === 'review');
  const errorInbox = inboxItems.some((i) => i.kind === 'error');
  const mainChat = normalizeThreadId(input.threadId) === '';
  const directApproval = mainChat
    ? Boolean(input.project?.leadNeedsApproval)
    : Boolean(input.thread?.needsApproval);
  // Base status from bootstrap is authoritative: stale tool signals must not
  // override done/idle/error/needs_input states (e.g. after an SSE reconnect).
  const signalStreaming = Boolean(input.signals?.streaming);
  const liveActive = base === 'working' || (signalStreaming && base === 'unknown');
  const turn = currentTurnMessages(input.signals);
  const { latestTool, pendingApproval, reportFailed } = scanTurn(turn, input.threadId);

  // Waiting for approval always wins over any other signal ("待批优先").
  if (approvalInbox || directApproval || (pendingApproval && liveActive)) {
    const terminalOnly = directApproval && !approvalInbox;
    return {
      kind: 'approval',
      label: '等待批准',
      detail: terminalOnly ? '在终端处理' : undefined,
      tone: 'waiting',
      animated: false,
    };
  }

  if (base === 'needs_input' || needsInbox) {
    return { kind: 'needs_input', label: '待输入', tone: 'waiting', animated: false };
  }
  if (
    liveActive &&
    latestTool &&
    latestTool.status === 'running' &&
    isAskToolName((latestTool.name || '').trim())
  ) {
    return waitingInput();
  }

  // A fresh running tool recovers from a stale failure as soon as it arrives.
  if (liveActive && latestTool && latestTool.status === 'running') {
    const cls = classifyTool(latestTool);
    if (cls.kind === 'reading') return active('reading', '正在阅读文件', cls.detail);
    if (cls.kind === 'editing') return active('editing', '正在修改代码', cls.detail);
    if (cls.kind === 'testing') return active('testing', '运行测试', cls.detail);
    if (cls.kind === 'needs_input') {
      return waitingInput();
    }
    return active('running', '运行中');
  }

  if (base === 'error' || errorInbox || reportFailed) {
    return { kind: 'failed', label: '失败', tone: 'failed', animated: false };
  }
  if (latestTool && latestTool.status === 'error' && (liveActive || base === 'error')) {
    return { kind: 'failed', label: '失败', tone: 'failed', animated: false };
  }

  if (liveActive) {
    const fromNote = parseStepNote(input.thread?.lastNote);
    if (fromNote) return fromNote;
    return active('running', '运行中');
  }

  if (base === 'done') return { kind: 'done', label: '已完成', tone: 'done', animated: false };
  if (base === 'idle') return { kind: 'idle', label: '空闲', tone: 'idle', animated: false };
  return { kind: 'unknown', label: '未知', tone: 'idle', animated: false };
}

export function liveStatusText(status: LiveStatus, includeDetail = true): string {
  if (includeDetail && status.detail) return `${status.label} · ${status.detail}`;
  return status.label;
}
