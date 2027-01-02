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
import { isPageHidden, subscribePageLifecycle } from '../../lib/visibility';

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
  /** Identity of the user turn anchoring these signals (last user message id). */
  turnKey?: string;
  /** Local ms timestamp when LiveStatusStore last accepted a signal update. */
  receivedAt?: number;
  /** Store-maintained flag: signals belong to an unfinished, active turn. */
  active?: boolean;
}

interface ConvRecord extends ConversationSignals {
  turnStart: number;
  endedTurnKey: string | null;
  sig: string;
  priorTurnKeys?: string[];
}

interface TurnTombstone {
  lastTurnKey: string;
  lastTurnStart: number;
  endedTurnKeys: string[];
}

export interface LiveStatusInput {
  projectId: string;
  /** Empty / undefined means the project's main conversation. */
  threadId?: string;
  thread?: WorkerThread;
  project?: Project;
  inbox?: InboxItem[];
  signals?: ConversationSignals;
  /** Local ms timestamp when the current bootstrap snapshot request started. */
  baseObservedAt?: number;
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

function parseTimeMs(iso?: string): number {
  if (!iso) return 0;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : 0;
}

function turnHasRunningTool(messages?: ChatMessage[]): boolean {
  if (!messages) return false;
  for (const m of messages) {
    for (const part of m.parts ?? []) {
      if (part.type === 'tool' && part.tool && part.tool.status === 'running') return true;
    }
  }
  return false;
}

function signalSignature(messages: ChatMessage[], streaming: boolean, active: boolean, turnKey: string): string {
  const tail = messages
    .slice(-6)
    .map((m) => {
      const parts = (m.parts ?? [])
        .map((p) =>
          p.type === 'tool' && p.tool
            ? `t:${p.tool.name}:${p.tool.status}:${(p.tool.summary || '').length}:${p.tool.filePath || ''}`
            : p.type === 'text'
              ? `x:${(p.text || '').length}`
              : p.type,
        )
        .join(',');
      return `${m.id}:${m.streaming ? 1 : 0}:${parts}`;
    })
    .join('|');
  return `${messages.length}:${tail}#${streaming ? 1 : 0}:${active ? 1 : 0}:${turnKey}`;
}

function bounded(value: string, max: number): string {
  const chars = Array.from(value);
  return chars.length > max ? chars.slice(0, max).join('') : value;
}

/* ------------------------------------------------------------------ */
/* Store: one subscription per bridge, no per-thread polling.          */
/* ------------------------------------------------------------------ */

export class LiveStatusStore {
  private convs = new Map<string, ConvRecord>();
  /** Ended-turn and last-turn tombstones survive visible resume clearSignals
   *  and reconcile cleanup so replayed old streams cannot resurrect turns. */
  private tombstones = new Map<string, TurnTombstone>();
  private listeners = new Set<() => void>();
  private version = 0;
  private attached = false;
  private offEvent?: () => void;
  private offLifecycle?: () => void;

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

  /**
   * Turn-aware cleanup used by rails. Never drops fresh signals that arrived
   * after this bootstrap snapshot request started (old snapshot must not wipe
   * a newer turn). Conversely, an authoritative non-working snapshot requested
   * AFTER those signals arrived proves prior running-tool signals are stale
   * and clears them so they cannot resurface on a later `working` snapshot.
   * Approval/error bases also win directly inside computeLiveStatus.
   */
  reconcile(
    projectId: string,
    threadId: string | undefined,
    baseStatus: string | undefined,
    baseFetchedAt: number,
    baseUpdatedAt?: string,
  ): void {
    const key = convKey(projectId, threadId);
    const entry = this.convs.get(key);
    if (!entry) return;
    if (baseStatus === 'working') return;
    // Even if this bootstrap fetch started after the last signal push, its
    // base `updatedAt` (live state since) may predate the current user turn
    // (stale snapshot taken before turn state settled). Keep active signals.
    const baseSinceMs = parseTimeMs(baseUpdatedAt);
    const turnNewerThanBase = entry.turnStart > 0 && baseSinceMs > 0 && entry.turnStart > baseSinceMs;
    if (entry.active && (turnNewerThanBase || (entry.receivedAt !== undefined && entry.receivedAt > baseFetchedAt))) return;
    if (this.convs.delete(key)) this.bump();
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
    this.offLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        // On visible return drop stale tool signals and let the panels resync
        // bootstrap from their shared visibility handler. Root marker is owned
        // by lib/visibility.ts and never touched by this store.
        if (!ev.hidden && !isPageHidden()) this.clearSignals();
      } else if (ev.type === 'online' || ev.type === 'offline') {
        // While hidden the panels stay frozen; resume clears them on show.
        if (!isPageHidden()) this.clearSignals();
      }
    });
    if (this.bridge) {
      this.offEvent = this.bridge.onEvent((ev) => this.handleEvent(ev));
    }
  }

  private detach() {
    if (!this.attached) return;
    this.attached = false;
    this.offEvent?.();
    this.offEvent = undefined;
    this.offLifecycle?.();
    this.offLifecycle = undefined;
  }

  private recordTombstone(key: string, turnKey: string, turnStart: number, ended: boolean) {
    if (!turnKey) return;
    let tb = this.tombstones.get(key);
    if (!tb) {
      tb = { lastTurnKey: turnKey, lastTurnStart: turnStart, endedTurnKeys: [] };
      this.tombstones.set(key, tb);
      if (this.tombstones.size > 256) {
        const first = this.tombstones.keys().next().value;
        if (first && first !== key) this.tombstones.delete(first);
      }
    }
    if (turnStart >= tb.lastTurnStart) {
      tb.lastTurnStart = turnStart;
      if (turnKey !== tb.lastTurnKey) {
        tb.lastTurnKey = turnKey;
      }
    }
    if (ended && !tb.endedTurnKeys.includes(turnKey)) {
      tb.endedTurnKeys.push(turnKey);
      if (tb.endedTurnKeys.length > 16) tb.endedTurnKeys.shift();
    }
  }

  private clearSignals() {
    if (this.convs.size === 0) return;
    this.convs.clear();
    // Note: tombstones intentionally retained across resume so late old frames
    // replayed right after show are still rejected by turn identity.
    this.bump();
  }

  private handleEvent(ev: PushEvent) {
    if (isPageHidden()) return; // paused while the page is in the background
    if (ev.type !== 'messages') return;
    const key = convKey(ev.projectId, ev.threadId);
    const incoming = Array.isArray(ev.messages) ? ev.messages : [];
    if (incoming.length === 0) return;

    const now = Date.now();
    const cur = this.convs.get(key);
    const tb = this.tombstones.get(key);
    const inLastUser = findLastUserIndex(incoming);
    const inTurnKey = inLastUser >= 0 ? String(incoming[inLastUser].id || '') : '';
    const inTurnStart = inLastUser >= 0 ? parseTimeMs(incoming[inLastUser].createdAt) : 0;

    // Reject frames belonging to a turn already observed to finish (even after
    // visible-resume clearSignals cleared active records).
    if (inTurnKey && tb && tb.endedTurnKeys.includes(inTurnKey) && cur?.turnKey !== inTurnKey) return;
    if (!cur && inTurnKey && inTurnKey !== tb?.lastTurnKey && inTurnStart > 0 && (tb?.lastTurnStart ?? 0) > inTurnStart) return;
    // Assistant-only partial stream without a user-turn anchor arriving after
    // resume (cur cleared) must never invent an active turn over a tombstone.
    if (!cur && inLastUser < 0 && tb) return;

    let next: ChatMessage[];
    let isNewTurn = false;
    let priorTurnKeys = cur?.priorTurnKeys ?? [];
    if (cur && cur.turnKey && inTurnKey && cur.turnKey !== inTurnKey) {
      // Never roll back a newer turn to an older or same-timestamp turn, even
      // for 200ms (or 0ms) gaps or frames arriving after a resume.
      if (priorTurnKeys.includes(inTurnKey)) return;
      if (inTurnStart > 0 && cur.turnStart > 0) {
        // Strictly older turns are always rejected. Equal-ms timestamps are
        // allowed ONLY for a never-before-seen turn id; priorTurnKeys above
        // already rejects late frames from the earlier turn (same-ms u1/u2).
        if (inTurnStart < cur.turnStart) return;
      } else if (cur.active) {
        // Missing timestamps cannot displace an active established turn.
        return;
      }
      isNewTurn = true;
      priorTurnKeys = [...priorTurnKeys, cur.turnKey].slice(-32);
      next = inLastUser >= 0 ? incoming.slice(inLastUser) : incoming.slice(-8);
    } else {
      const prev = cur?.messages ?? [];
      const merged = mergeChatMessages(prev, incoming);
      const lastUser = findLastUserIndex(merged);
      next = lastUser >= 0 ? merged.slice(lastUser) : merged;
    }
    if (next.length > MAX_LIVE_MESSAGES) next = next.slice(next.length - MAX_LIVE_MESSAGES);

    const lastUserAfter = findLastUserIndex(next);
    const nextTurnKey =
      lastUserAfter >= 0
        ? String(next[lastUserAfter].id || '')
        : inTurnKey || (cur?.turnKey ?? '');
    const nextTurnStart =
      lastUserAfter >= 0
        ? parseTimeMs(next[lastUserAfter].createdAt)
        : inTurnStart || cur?.turnStart || 0;

    // Late streaming frame for a turn already observed to finish must not
    // resurrect a terminal state. A genuinely new turn has a new user message id.
    if (cur && cur.endedTurnKey && nextTurnKey && cur.endedTurnKey === nextTurnKey) return;

    const hasRunTool = turnHasRunningTool(next);
    const hasStreamMsg = next.some((m) => Boolean(m.streaming));
    const pushStreaming = Boolean(ev.streaming) || hasStreamMsg;
    const lastTurnMsg = next[next.length - 1];
    const userPromptAtTail =
      lastTurnMsg?.role === 'user' &&
      nextTurnStart > 0 &&
      now - nextTurnStart > -10_000 &&
      now - nextTurnStart < 30_000;
    const freshUserTurn = (isNewTurn && nextTurnStart > 0 && Math.abs(now - nextTurnStart) < 30_000) || userPromptAtTail;

    let active: boolean;
    let endedTurnKey: string | null = cur && cur.endedTurnKey !== nextTurnKey ? cur.endedTurnKey : null;
    if (hasRunTool || pushStreaming || freshUserTurn) {
      active = true;
      if (endedTurnKey === nextTurnKey) endedTurnKey = null;
    } else {
      active = false;
      if (nextTurnKey) endedTurnKey = nextTurnKey;
    }

    const sig = signalSignature(next, pushStreaming, active, nextTurnKey);
    if (cur && cur.sig === sig) return;
    this.convs.set(key, {
      messages: next,
      streaming: pushStreaming,
      turnKey: nextTurnKey,
      turnStart: nextTurnStart,
      receivedAt: now,
      active,
      endedTurnKey,
      sig,
      priorTurnKeys,
    });
    this.recordTombstone(key, nextTurnKey, nextTurnStart, !active && Boolean(endedTurnKey));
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
  const signalStreaming = Boolean(input.signals?.streaming);
  const turn = currentTurnMessages(input.signals);
  const { latestTool, pendingApproval, reportFailed } = scanTurn(turn, input.threadId);
  const turnActive = input.signals
    ? (input.signals.active ??
        (signalStreaming || turnHasRunningTool(turn) || turn.some((m) => Boolean(m.streaming))))
    : false;
  // A bootstrap snapshot may predate the new turn (old `done`/`idle` snapshot
  // fetched before the new turn's streaming/tool frames). Fresh signals that
  // provably postdate this snapshot override stale done/idle/unknown; approval,
  // needs_input and error bases are never preempted. Conversely, once signals
  // for the current turn have settled (active=false) or predate base status,
  // they never override a terminal snapshot (late old stream protection).
  const baseSinceMs = mainChat ? 0 : parseTimeMs(input.thread?.updatedAt);
  const rawSignalMsgs = input.signals?.messages ?? [];
  const lastUserIdx = findLastUserIndex(rawSignalMsgs);
  const turnStartMs = lastUserIdx >= 0 ? parseTimeMs(rawSignalMsgs[lastUserIdx].createdAt) : 0;
  const receivedAfterBoot =
    input.baseObservedAt !== undefined &&
    input.signals?.receivedAt !== undefined &&
    input.signals.receivedAt > input.baseObservedAt;
  const turnNotAfterBaseSince = turnStartMs > 0 && baseSinceMs > 0 && turnStartMs < baseSinceMs;
  // A signal from a turn whose user prompt predates the non-working snapshot's
  // status timestamp (thread.updatedAt = Live.Since) is an older-turn stream;
  // a fresh local receipt time must NOT let it override terminal done/idle.
  const freshSignal =
    turnActive &&
    !turnNotAfterBaseSince &&
    (receivedAfterBoot ||
      (turnStartMs > 0 && baseSinceMs > 0 && turnStartMs > baseSinceMs) ||
      base === 'unknown' ||
      (input.baseObservedAt === undefined && (signalStreaming || turnHasRunningTool(turn))));
  const liveActive =
    base === 'working' || (freshSignal && (base === 'done' || base === 'idle' || base === 'unknown'));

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
    // P2-1: once current-turn signal messages are available, a finished tool
    // followed by summary generation must show generic running state, never a
    // stale lastNote claiming to still edit/test an old file. Only use lastNote
    // when current-turn signals have not arrived yet (initial bootstrap).
    if (turn.length === 0) {
      const fromNote = parseStepNote(input.thread?.lastNote);
      if (fromNote) return fromNote;
    }
    return active('running', '运行中');
  }

  if (base === 'done') return { kind: 'done', label: '已完成', tone: 'done', animated: false };
  if (base === 'idle') return { kind: 'idle', label: '空闲', tone: 'idle', animated: false };
  return { kind: 'unknown', label: '未知', tone: 'idle', animated: false };
}

/**
 * Whether WorkingStrip should show a member chip for this live status: active
 * running steps only. Approval, needs_input, failure and terminal states hide.
 */
export function isWorkingLiveStatus(status: LiveStatus): boolean {
  return (
    status.kind === 'reading' ||
    status.kind === 'editing' ||
    status.kind === 'testing' ||
    status.kind === 'running'
  );
}

export function liveStatusText(status: LiveStatus, includeDetail = true): string {
  if (includeDetail && status.detail) return `${status.label} · ${status.detail}`;
  return status.label;
}
