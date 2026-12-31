/// <reference path="./css.d.ts" />
import * as React from 'react';
import type {
  AgentKind,
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ModelOption,
  QueueItem,
  QueueOpResult,
  WorkerThread,
} from '../../api/types';
import { AgentIcon } from './AgentIcon';
import { MessageList } from './MessageList';
import {
  Composer,
  composerAgentLabel,
  getStoredComposerAgent,
  modelsForAgent,
  type ComposerHandle,
} from './Composer';
import { InlineApprovalBar } from './InlineApprovalBar';
import { SendQueueTray } from './SendQueueTray';
import {
  createQueueItemId,
  createQueueRequestId,
  errorText,
  isUnknownDeliveryError,
  loadLocalQueue,
  mergeQueueForDisplay,
  queueForTarget,
  queueTargetKey,
  reconcileLocalQueue,
  saveLocalQueue,
  type LocalQueueItem,
} from './sendQueue';
import { EmptyState } from './EmptyState';
import { WorkingStrip } from './WorkingStrip';
import { matchesConversationEvent, mergeChatMessages } from './messageMerge';
import '../../styles/tokens.css';
import './ChatView.css';

export interface ChatViewProps {
  projectId: string;
  threadId?: string;
  title?: string;
  bridge?: ApiBridge;
  activeWorkers?: WorkerThread[];
  onOpenTask?: (id: string) => void;
  onOpenThread?: (id: string) => void;
  onOpenPanel?: (tab: 'tasks' | 'context' | 'diff') => void;
  onOpenInbox?: () => void;
}

function getBridge(explicit?: ApiBridge): ApiBridge | undefined {
  if (explicit) return explicit;
  if (typeof window !== 'undefined' && window.superiu) return window.superiu;
  return undefined;
}

function normalizeThread(threadId?: string): string | undefined {
  return threadId && threadId.trim() !== '' ? threadId : undefined;
}

function errorMessage(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === 'string') return e;
  return 'Unknown error';
}

export function ChatView({
  projectId,
  threadId,
  title,
  bridge: bridgeProp,
  activeWorkers,
  onOpenTask,
  onOpenThread,
  onOpenPanel,
  onOpenInbox,
}: ChatViewProps) {
  const bridge = getBridge(bridgeProp);
  const currentThreadId = normalizeThread(threadId);

  const [bootstrap, setBootstrap] = React.useState<BootstrapData | null>(null);
  const [messages, setMessages] = React.useState<ChatMessage[]>([]);
  const [fetchedTitle, setFetchedTitle] = React.useState<string | undefined>(undefined);
  const [loading, setLoading] = React.useState<boolean>(true);
  const [error, setError] = React.useState<string | null>(null);
  const [sending, setSending] = React.useState(false);
  const [composerAgent, setComposerAgent] = React.useState<string>(() => getStoredComposerAgent());
  const [selectedModel, setSelectedModel] = React.useState<string>('');
  const [scrolled, setScrolled] = React.useState(false);
  const [atBottom, setAtBottom] = React.useState(true);
  const [localQueue, setLocalQueue] = React.useState<LocalQueueItem[]>(() => loadLocalQueue());
  const [queueBusy, setQueueBusy] = React.useState<{
    id: string | null;
    action: 'edit' | 'discard' | 'resend' | 'resume' | 'verify' | null;
  }>({ id: null, action: null });
  const [queueError, setQueueError] = React.useState<string | null>(null);
  const [queueNotice, setQueueNotice] = React.useState<string | null>(null);

  const scrollRef = React.useRef<HTMLDivElement | null>(null);
  const composerRef = React.useRef<ComposerHandle | null>(null);
  const initialReqRef = React.useRef(0);
  const silentSeqRef = React.useRef(0);
  const bootReqRef = React.useRef(0);
  const mountedRef = React.useRef(true);
  const bootstrapRef = React.useRef<BootstrapData | null>(null);
  const errorSourceRef = React.useRef<'messages' | 'bootstrap' | null>(null);
  const atBottomRef = React.useRef(true);
  const forceScrollRef = React.useRef(true);
  const scrolledRef = React.useRef(false);
  const targetKey = queueTargetKey(projectId, currentThreadId);
  const targetRef = React.useRef({ projectId, threadId: currentThreadId });
  targetRef.current = { projectId, threadId: currentThreadId };
  const targetKeyRef = React.useRef(targetKey);
  targetKeyRef.current = targetKey;
  const localQueueRef = React.useRef(localQueue);
  const bootstrapVersionRef = React.useRef(0);
  const serverQueueRef = React.useRef<QueueItem[]>([]);
  const queueInFlightRef = React.useRef<Set<string>>(new Set());
  const applyLocalQueue = React.useCallback(
    (updater: (prev: LocalQueueItem[]) => LocalQueueItem[]) => {
      const next = updater(localQueueRef.current);
      if (next === localQueueRef.current) return;
      localQueueRef.current = next;
      saveLocalQueue(next);
      setLocalQueue(next);
    },
    [],
  );

  React.useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  React.useEffect(() => {
    bootstrapRef.current = bootstrap;
  }, [bootstrap]);

  const setScopedError = React.useCallback(
    (source: 'messages' | 'bootstrap', message: string | null) => {
      if (message === null) {
        if (errorSourceRef.current === source) {
          errorSourceRef.current = null;
          setError(null);
        }
        return;
      }
      errorSourceRef.current = source;
      setError(message);
    },
    [],
  );

  /* ----------------------------- data ----------------------------- */

  const loadMessages = React.useCallback(
    async (opts?: { silent?: boolean }) => {
      const silent = !!opts?.silent;
      if (!bridge) {
        if (!silent) setLoading(false);
        return;
      }

      if (silent) {
        // Silent refresh: never invalidates a non-silent load's request id.
        // Only the latest silent request is allowed to apply its response.
        const seq = ++silentSeqRef.current;
        try {
          const res = await bridge.getMessages({
            projectId,
            threadId: currentThreadId,
            limit: 200,
          });
          if (!mountedRef.current || seq !== silentSeqRef.current) return;
          setMessages((prev) => mergeChatMessages(prev, res.messages ?? [], { replaceAll: true }));
          if (res.title) setFetchedTitle(res.title);
          setScopedError('messages', null);
        } catch {
          // Silent refresh failures are intentionally not surfaced in the banner.
        } finally {
          if (mountedRef.current && seq === silentSeqRef.current) {
            setLoading(false);
          }
        }
        return;
      }

      // Non-silent load: supersedes older non-silent loads and in-flight silent refreshes.
      const reqId = ++initialReqRef.current;
      silentSeqRef.current++;
      setLoading(true);
      try {
        const res = await bridge.getMessages({
          projectId,
          threadId: currentThreadId,
          limit: 200,
        });
        if (!mountedRef.current || reqId !== initialReqRef.current) return;
        setMessages((prev) => mergeChatMessages(prev, res.messages ?? []));
        if (res.title) setFetchedTitle(res.title);
        setScopedError('messages', null);
        forceScrollRef.current = true;
      } catch (e) {
        if (mountedRef.current && reqId === initialReqRef.current) {
          setScopedError('messages', '无法加载对话，请检查连接后重试');
        }
      } finally {
        if (mountedRef.current && reqId === initialReqRef.current) {
          setLoading(false);
        }
      }
    },
    [bridge, projectId, currentThreadId, setScopedError],
  );

  const loadBootstrap = React.useCallback(
    async (silent?: boolean): Promise<BootstrapData | null> => {
      if (!bridge) return null;
      const req = ++bootReqRef.current;
      try {
        const data = await bridge.getBootstrap();
        if (!mountedRef.current || req !== bootReqRef.current) return null;
        setBootstrap(data);
        bootstrapRef.current = data;
        setScopedError('bootstrap', null);
        bootstrapVersionRef.current += 1;
        const target = targetRef.current;
        const key = queueTargetKey(target.projectId, target.threadId);
        const server = queueForTarget(data, target);
        const reconciled = reconcileLocalQueue(
          localQueueRef.current,
          server.items,
          key,
          bootstrapVersionRef.current,
        );
        if (reconciled.changed) applyLocalQueue(() => reconciled.items);
        return data;
      } catch (e) {
        if (!silent && mountedRef.current && req === bootReqRef.current) {
          setScopedError('bootstrap', '无法加载项目信息，请检查连接后重试');
        }
        return null;
      }
    },
    [bridge, projectId, setScopedError, applyLocalQueue],
  );

  // Reset the selected model whenever the project changes so a previous
  // project's model id is never sent to the new project.
  React.useEffect(() => {
    setSelectedModel('');
  }, [projectId]);

  // Initial load + reload when conversation changes.
  React.useEffect(() => {
    setMessages([]);
    setFetchedTitle(undefined);
    setError(null);
    errorSourceRef.current = null;
    setSending(false);
    atBottomRef.current = true;
    forceScrollRef.current = true;
    setAtBottom(true);
    scrolledRef.current = false;
    setScrolled(false);
    void loadMessages();
  }, [loadMessages]);

  React.useEffect(() => {
    void loadBootstrap();
  }, [loadBootstrap]);

  // Live push events.
  React.useEffect(() => {
    if (!bridge) return;
    const off = bridge.onEvent((ev) => {
      // Background tabs pause view refreshes; visibilitychange catches up.
      if (typeof document !== 'undefined' && document.hidden) return;
      if (ev.type === 'messages') {
        const matched = matchesConversationEvent(
          { projectId: ev.projectId, threadId: ev.threadId },
          { projectId, threadId: currentThreadId },
          bootstrapRef.current?.threads ?? [],
        );
        if (!matched) return;
        // Discard in-flight silent refreshes that may be older than this push.
        silentSeqRef.current++;
        setMessages((prev) => mergeChatMessages(prev, ev.messages ?? []));
        setScopedError('messages', null);
        setLoading(false);
      } else if (ev.type === 'inbox') {
        setBootstrap((prev) => (prev ? { ...prev, inbox: ev.items } : prev));
      } else if (ev.type === 'threads' || ev.type === 'snapshot') {
        void loadBootstrap(true);
        void loadMessages({ silent: true });
      }
    });
    return off;
  }, [bridge, projectId, currentThreadId, loadBootstrap, loadMessages, setScopedError]);

  React.useEffect(() => {
    if (!bridge || typeof document === 'undefined') return;
    const onVisible = () => {
      if (document.hidden) return;
      void loadBootstrap(true);
      void loadMessages({ silent: true });
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  }, [bridge, loadBootstrap, loadMessages]);

  /* ---------------------------- derived --------------------------- */

  const project = React.useMemo(
    () => (bootstrap?.projects ?? []).find((p) => p.id === projectId),
    [bootstrap, projectId],
  );

  const models: ModelOption[] = bootstrap?.models ?? [];

  const allWorkers = React.useMemo<WorkerThread[]>(() => {
    if (activeWorkers) return activeWorkers;
    return bootstrap?.threads ?? [];
  }, [activeWorkers, bootstrap]);

  const workingWorkers = React.useMemo(
    () => allWorkers.filter((w) => w.status === 'working' && (!w.projectId || w.projectId === projectId)),
    [allWorkers, projectId],
  );

  const currentWorker = currentThreadId
    ? allWorkers.find((w) => w.id === currentThreadId)
    : undefined;

  const currentAgent: AgentKind = currentWorker?.agent ?? project?.leadAgent ?? 'claude';

  const streaming = React.useMemo(() => messages.some((m) => m.streaming), [messages]);

  const threadWorking = currentThreadId
    ? workingWorkers.some((w) => w.id === currentThreadId)
    : project?.leadStatus === 'working';

  const working = sending || streaming || !!threadWorking;

  // Steering capability comes from the backend; fall back conservatively for
  // older payloads. Non-lossless engines require an explicit interrupt choice.
  const targetNativeSteer = React.useMemo(() => {
    if (currentThreadId) {
      if (currentWorker && typeof currentWorker.nativeSteer === 'boolean') {
        return currentWorker.nativeSteer;
      }
      const fromBoot = (bootstrap?.threads ?? []).find((t) => t.id === currentThreadId);
      if (fromBoot && typeof fromBoot.nativeSteer === 'boolean') return fromBoot.nativeSteer;
    } else if (project && typeof project.nativeSteer === 'boolean') {
      return project.nativeSteer;
    }
    return currentAgent === 'pi' || currentAgent === 'claude' || currentAgent === 'codex';
  }, [bootstrap, currentThreadId, currentWorker, project, currentAgent]);

  const contextPercent = React.useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const p = messages[i].contextPercent;
      if (p !== undefined && p !== null) return p;
    }
    return currentWorker?.contextPercent;
  }, [messages, currentWorker]);

  const headerTitle = title || fetchedTitle || project?.name || 'Conversation';

  const selectedModelLabel = React.useMemo(() => {
    const options = modelsForAgent(composerAgent);
    const found = options.find((m) => m.id === selectedModel);
    if (found) return found.label;
    if (selectedModel) return `${composerAgentLabel(composerAgent)} · ${selectedModel}`;
    const defaultOpt = options[0];
    return defaultOpt ? defaultOpt.label : `${composerAgentLabel(composerAgent)} · 默认模型`;
  }, [selectedModel, composerAgent]);

  const inlineInboxItems = React.useMemo(
    () =>
      (bootstrap?.inbox ?? []).filter(
        (item) =>
          item.projectId === projectId &&
          (item.kind === 'approval' || item.kind === 'permission' || item.kind === 'question'),
      ),
    [bootstrap, projectId],
  );

  const targetQueue = React.useMemo(
    () => queueForTarget(bootstrap, { projectId, threadId: currentThreadId }),
    [bootstrap, projectId, currentThreadId],
  );
  serverQueueRef.current = targetQueue.items;

  const displayQueue = React.useMemo(
    () => mergeQueueForDisplay(targetQueue.items, localQueue, targetKey),
    [targetQueue.items, localQueue, targetKey],
  );

  /* ---------------------------- actions --------------------------- */

  const legacySend = React.useCallback(
    async (trimmed: string): Promise<boolean> => {
      if (!bridge) return false;
      const tempId = `local-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      const optimistic: ChatMessage = {
        id: tempId,
        role: 'user',
        authorLabel: 'You',
        createdAt: new Date().toISOString(),
        parts: [{ type: 'text', text: trimmed }],
      };
      forceScrollRef.current = true;
      setMessages((prev) => [...prev, optimistic]);
      setSending(true);
      errorSourceRef.current = null;
      setError(null);
      try {
        const res = await bridge.sendMessage({
          projectId,
          threadId: currentThreadId,
          text: trimmed,
          agent: composerAgent,
          model: selectedModel || undefined,
        });
        if (res && res.ok === false) {
          throw new Error('Failed to send message');
        }
        const returned = res?.message;
        setMessages((prev) => {
          if (!returned) return prev;
          if (returned.role === 'user') {
            const withoutTemp = prev.filter((m) => m.id !== tempId);
            return mergeChatMessages(withoutTemp, [returned]);
          }
          return mergeChatMessages(prev, [returned]);
        });
        return true;
      } catch (e) {
        setMessages((prev) => prev.filter((m) => m.id !== tempId));
        setScopedError('messages', '发送失败，请重试');
        return false;
      } finally {
        setSending(false);
      }
    },
    [bridge, projectId, currentThreadId, selectedModel, composerAgent, setScopedError],
  );

  const handleSend = React.useCallback(
    async (
      text: string,
      mode: 'queue' | 'steer' = 'queue',
      confirmInterrupt = false,
    ): Promise<boolean> => {
      if (!bridge) {
        setScopedError('messages', '未连接后端，无法发送');
        return false;
      }
      const trimmed = text.trim();
      if (!trimmed) return false;
      setQueueError(null);
      setQueueNotice(null);
      errorSourceRef.current = null;
      setError(null);

      if (mode === 'steer') {
        if (!bridge.steerMessage) {
          const msg = '当前后端不支持立即插话，内容已保留';
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
      } else if (!bridge.enqueueMessage) {
        if (working) {
          const msg = '当前后端不支持排队发送，请停止当前回复后再发送';
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
        return legacySend(trimmed);
      }

      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const itemId = createQueueItemId();
      const requestId = createQueueRequestId();
      const agent = composerAgent;
      const model = selectedModel || undefined;
      applyLocalQueue((prev) => [
        ...prev,
        {
          id: itemId,
          text: trimmed,
          targetKey: key,
          state: 'sending',
          confirmed: false,
          agent,
          model,
        },
      ]);

      const settleTerminal = async (delivery: string) => {
        applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
        await loadBootstrap(true);
        if (delivery === 'delivered') {
          setQueueNotice('消息已确认送达，无需重试');
          void loadMessages({ silent: true });
        } else if (delivery === 'discarded') {
          setQueueNotice('消息已撤回，不会重发');
        }
        return true;
      };

      const markQueued = async (serverId: string, state: 'queued' | 'uncertain') => {
        const minVersion = bootstrapVersionRef.current + 1;
        applyLocalQueue((prev) =>
          prev.map((it) =>
            it.id === itemId
              ? {
                  ...it,
                  id: serverId,
                  state,
                  confirmed: true,
                  minBootstrapVersion: minVersion,
                  error: state === 'uncertain' ? '状态未知，请核实' : undefined,
                }
              : it,
          ),
        );
        await loadBootstrap(true);
        if (state === 'uncertain') {
          setQueueError('发送状态未知，内容已保留在待发列表，请核实后再决定是否重试');
        }
        return true;
      };

      try {
        const call = mode === 'steer' ? bridge.steerMessage! : bridge.enqueueMessage!;
        const res = await call.call(bridge, {
          projectId: target.projectId,
          threadId: target.threadId,
          text: trimmed,
          itemId,
          requestId,
          agent,
          model,
          ...(mode === 'steer' ? { confirmInterrupt } : {}),
        });
        if (!res || res.ok === false) {
          throw new Error(res?.error || '发送失败，请重试');
        }
        const serverId = res.id || itemId;
        const delivery = res.delivery || '';
        if (delivery === 'sent' || delivery === 'delivered' || delivery === 'discarded') {
          if (delivery === 'sent') {
            applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
            await loadBootstrap(true);
            void loadMessages({ silent: true });
            return true;
          }
          return settleTerminal(delivery);
        }
        if (delivery === 'uncertain') {
          return markQueued(serverId, 'uncertain');
        }
        return markQueued(serverId, 'queued');
      } catch (e) {
        // Unknown delivery: verify the logical item ID against durable queue
        // and receipts. Never infer "not delivered" just from absence in Queue.
        if (!isUnknownDeliveryError(e)) {
          applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
          const msg = errorText(e, '发送失败，请重试');
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
        let outcome: QueueOpResult | null = null;
        if (bridge.verifyQueuedMessage) {
          try {
            outcome = await bridge.verifyQueuedMessage({
              projectId: target.projectId,
              threadId: target.threadId,
              itemId,
            });
          } catch (ve) {
            if (!errorText(ve, '').includes('不支持')) outcome = null;
          }
        }
        if (outcome && outcome.delivery && outcome.delivery !== 'unknown') {
          const delivery = outcome.delivery;
          if (delivery === 'delivered' || delivery === 'discarded') {
            return settleTerminal(delivery);
          }
          if (delivery === 'uncertain') return markQueued(outcome.id || itemId, 'uncertain');
          return markQueued(outcome.id || itemId, 'queued');
        }
        // Older daemon fallback: check the queue snapshot once.
        try {
          const data = await bridge.getBootstrap();
          const server = queueForTarget(data, target);
          if (server.items.some((it) => it.id === itemId)) {
            return markQueued(itemId, 'queued');
          }
        } catch {
          /* keep content as uncertain below */
        }
        applyLocalQueue((prev) =>
          prev.map((it) =>
            it.id === itemId
              ? { ...it, state: 'uncertain', error: '状态未知，请核实' }
              : it,
          ),
        );
        setQueueError('发送状态未知，无法确认是否已送达；内容已保留，请核实后再决定是否重试');
        return true;
      }
    },
    [
      bridge,
      projectId,
      currentThreadId,
      working,
      composerAgent,
      selectedModel,
      applyLocalQueue,
      loadBootstrap,
      loadMessages,
      legacySend,
      setScopedError,
    ],
  );

  const beginQueueOp = React.useCallback(
    (id: string, action: 'edit' | 'discard' | 'resend' | 'resume' | 'verify'): boolean => {
      const guard = `${action}:${id}`;
      if (queueInFlightRef.current.size > 0 || queueInFlightRef.current.has(guard)) return false;
      queueInFlightRef.current.add(guard);
      setQueueBusy({ id, action });
      setQueueError(null);
      setQueueNotice(null);
      return true;
    },
    [],
  );

  const endQueueOp = React.useCallback(() => {
    queueInFlightRef.current.clear();
    setQueueBusy({ id: null, action: null });
  }, []);

  const verifyTargetItem = React.useCallback(
    async (target: { projectId: string; threadId?: string }, id: string): Promise<QueueOpResult | null> => {
      if (!bridge?.verifyQueuedMessage) return null;
      try {
        return await bridge.verifyQueuedMessage({
          projectId: target.projectId,
          threadId: target.threadId,
          itemId: id,
        });
      } catch (e) {
        if (errorText(e, '').includes('不支持')) return null;
        throw e;
      }
    },
    [bridge],
  );

  const handleQueueEdit = React.useCallback(
    async (id: string, text: string): Promise<boolean> => {
      const next = text.trim();
      if (!next || !beginQueueOp(id, 'edit')) return false;
      try {
        const target = { projectId, threadId: currentThreadId };
        const key = queueTargetKey(projectId, currentThreadId);
        const serverItem = serverQueueRef.current.find((it) => it.id === id);
        const localItem = localQueueRef.current.find(
          (it) => it.id === id && it.targetKey === key,
        );
        if (!serverItem) {
          if (!localItem) {
            setQueueError('消息已送达或不存在，无法修改');
            void loadBootstrap(true);
            return false;
          }
          applyLocalQueue((prev) =>
            prev.map((it) =>
              it.id === id ? { ...it, text: next, error: undefined } : it,
            ),
          );
          return true;
        }
        if (!bridge?.editQueuedMessage) {
          setQueueError('当前后端不支持修改待发消息，内容未变');
          return false;
        }
        const res = await bridge.editQueuedMessage({
          projectId: target.projectId,
          threadId: target.threadId,
          itemId: id,
          text: next,
          requestId: createQueueRequestId(),
        });
        if (!res || res.ok === false) throw new Error(res?.error || '修改失败，请重试');
        await loadBootstrap(true);
        return true;
      } catch (e) {
        setQueueError(errorText(e, '修改失败，请重试'));
        void loadBootstrap(true);
        return false;
      } finally {
        endQueueOp();
      }
    },
    [bridge, projectId, currentThreadId, applyLocalQueue, beginQueueOp, endQueueOp, loadBootstrap],
  );

  const handleQueueDiscard = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'discard')) return false;
      try {
        const target = { projectId, threadId: currentThreadId };
        const key = queueTargetKey(projectId, currentThreadId);
        const serverItem = serverQueueRef.current.find((it) => it.id === id);
        if (!serverItem) {
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          return true;
        }
        if (!bridge?.discardQueuedMessage) {
          setQueueError('当前后端不支持撤回待发消息，内容已保留');
          return false;
        }
        const res = await bridge.discardQueuedMessage({
          projectId: target.projectId,
          threadId: target.threadId,
          itemId: id,
          requestId: createQueueRequestId(),
        });
        if (!res || res.ok === false) throw new Error(res?.error || '撤回失败，请重试');
        if (res.delivery === 'delivered') {
          applyLocalQueue((prev) => prev.filter((it) => it.id !== id));
          setQueueNotice('消息已送达，无法撤回');
          await loadBootstrap(true);
          void loadMessages({ silent: true });
          return true;
        }
        applyLocalQueue((prev) => prev.filter((it) => it.id !== id));
        await loadBootstrap(true);
        return true;
      } catch (e) {
        setQueueError(errorText(e, '撤回失败，请重试'));
        await loadBootstrap(true);
        return false;
      } finally {
        endQueueOp();
      }
    },
    [bridge, projectId, currentThreadId, applyLocalQueue, beginQueueOp, endQueueOp, loadBootstrap, loadMessages],
  );

  const handleQueueResend = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'resend')) return false;
      try {
        const target = { projectId, threadId: currentThreadId };
        const key = queueTargetKey(projectId, currentThreadId);
        const serverItem = serverQueueRef.current.find((it) => it.id === id);
        const localItem = localQueueRef.current.find(
          (it) => it.id === id && it.targetKey === key,
        );
        if (serverItem) {
          if (!bridge?.resendQueuedMessage) {
            setQueueError('当前后端不支持重试待发消息，内容已保留');
            return false;
          }
          const res = await bridge.resendQueuedMessage({
            projectId: target.projectId,
            threadId: target.threadId,
            itemId: id,
            requestId: createQueueRequestId(),
          });
          if (!res || res.ok === false) throw new Error(res?.error || '重试失败，请重试');
          if (res.delivery === 'delivered' || res.delivery === 'discarded') {
            applyLocalQueue((prev) => prev.filter((it) => it.id !== id));
            setQueueNotice(
              res.delivery === 'delivered' ? '消息已确认送达，无需重试' : '消息已撤回，不会重发',
            );
            await loadBootstrap(true);
            if (res.delivery === 'delivered') void loadMessages({ silent: true });
            return true;
          }
          await loadBootstrap(true);
          return true;
        }
        if (!localItem) {
          setQueueError('待发消息已不存在');
          void loadBootstrap(true);
          return false;
        }
        // Local-only item: verify the same durable ID first. If the daemon
        // proves a terminal/pending outcome, never submit a second request.
        const verified = await verifyTargetItem(target, id);
        if (verified && verified.delivery && verified.delivery !== 'unknown') {
          if (verified.delivery === 'delivered' || verified.delivery === 'discarded') {
            applyLocalQueue((prev) => prev.filter((it) => it.id !== id));
            setQueueNotice(
              verified.delivery === 'delivered'
                ? '消息已确认送达，无需重试'
                : '消息已撤回，不会重发',
            );
            await loadBootstrap(true);
            if (verified.delivery === 'delivered') void loadMessages({ silent: true });
            return true;
          }
          // The backend has a durable record for this ID, so the server copy
          // now owns it; drop the local-only placeholder before refreshing.
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          await loadBootstrap(true);
          if (verified.delivery === 'uncertain') {
            setQueueError('状态未知：仍未确认是否已送达；请核对对话后再决定是否重试');
          }
          return true;
        }
        if (!bridge?.enqueueMessage) {
          setQueueError('当前后端不支持重试发送，内容已保留');
          return false;
        }
        const res = await bridge.enqueueMessage({
          projectId: target.projectId,
          threadId: target.threadId,
          text: localItem.text,
          itemId: localItem.id,
          requestId: createQueueRequestId(),
          agent: localItem.agent,
          model: localItem.model,
        });
        if (!res || res.ok === false) throw new Error(res?.error || '重试失败，请重试');
        if (res.delivery === 'delivered' || res.delivery === 'discarded') {
          applyLocalQueue((prev) => prev.filter((it) => it.id !== id));
          setQueueNotice(
            res.delivery === 'delivered' ? '消息已确认送达，无需重试' : '消息已撤回，不会重发',
          );
          await loadBootstrap(true);
          if (res.delivery === 'delivered') void loadMessages({ silent: true });
          return true;
        }
        const minVersion = bootstrapVersionRef.current + 1;
        applyLocalQueue((prev) =>
          prev.map((it) =>
            it.id === id
              ? {
                  ...it,
                  state: res.delivery === 'uncertain' ? 'uncertain' : 'queued',
                  confirmed: true,
                  minBootstrapVersion: minVersion,
                  error: res.delivery === 'uncertain' ? '状态未知，请核实' : undefined,
                }
              : it,
          ),
        );
        await loadBootstrap(true);
        if (res.delivery === 'uncertain') {
          setQueueError('发送状态未知，内容已保留在待发列表，请核实后再决定是否重试');
        }
        return true;
      } catch (e) {
        setQueueError(errorText(e, '重试失败，请重试'));
        void loadBootstrap(true);
        return false;
      } finally {
        endQueueOp();
      }
    },
    [bridge, projectId, currentThreadId, applyLocalQueue, beginQueueOp, endQueueOp, loadBootstrap, loadMessages, verifyTargetItem],
  );

  const handleQueueVerify = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'verify')) return false;
      try {
        const target = { projectId, threadId: currentThreadId };
        const key = queueTargetKey(projectId, currentThreadId);
        let outcome: QueueOpResult | null = null;
        try {
          outcome = await verifyTargetItem(target, id);
        } catch (e) {
          setQueueError(errorText(e, '核实失败，请重试'));
          return false;
        }
        if (outcome) {
          const delivery = outcome.delivery || '';
          if (delivery === 'delivered' || delivery === 'discarded') {
            applyLocalQueue((prev) =>
              prev.filter((it) => !(it.id === id && it.targetKey === key)),
            );
            setQueueNotice(
              delivery === 'delivered' ? '已确认送达，无需重试' : '消息已撤回，不会重发',
            );
            await loadBootstrap(true);
            if (delivery === 'delivered') void loadMessages({ silent: true });
            return true;
          }
          if (delivery === 'unknown' || !delivery) {
            setQueueError('记录中未找到这条消息，无法确认是否已送达；请核对对话后再决定是否重试');
            return false;
          }
          // Verified record exists on the server side: remove the local-only
          // placeholder and let the authoritative snapshot render it.
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          await loadBootstrap(true);
          if (delivery === 'uncertain') {
            setQueueError('状态未知：仍未确认是否已送达；请核对对话后再决定是否重试');
          } else {
            setQueueError(null);
          }
          return true;
        }
        // Older daemon fallback: only the queue snapshot is available. Absence
        // cannot prove non-delivery, so keep the item uncertain and warn.
        const data = await loadBootstrap(true);
        const server = queueForTarget(data, target);
        if (server.items.some((it) => it.id === id)) {
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          setQueueError(null);
          return true;
        }
        setQueueError('无法查询送达记录，队列中也没有该消息；请核对对话后再决定是否重试');
        return false;
      } finally {
        endQueueOp();
      }
    },
    [beginQueueOp, endQueueOp, loadBootstrap, loadMessages, projectId, currentThreadId, applyLocalQueue, verifyTargetItem],
  );

  const handleResumeQueue = React.useCallback(async (): Promise<boolean> => {
    if (!beginQueueOp('__queue__', 'resume')) return false;
    try {
      if (!bridge?.resumeQueue) {
        setQueueError('当前后端不支持继续发送队列');
        return false;
      }
      const res = await bridge.resumeQueue({
        projectId,
        threadId: currentThreadId,
        requestId: createQueueRequestId(),
      });
      if (!res || res.ok === false) throw new Error(res?.error || '继续发送失败，请重试');
      await loadBootstrap(true);
      return true;
    } catch (e) {
      setQueueError(errorText(e, '继续发送失败，请重试'));
      void loadBootstrap(true);
      return false;
    } finally {
      endQueueOp();
    }
  }, [bridge, projectId, currentThreadId, beginQueueOp, endQueueOp, loadBootstrap]);

  const handleStop = React.useCallback(async () => {
    if (!bridge) return;
    try {
      await bridge.interrupt({ projectId, threadId: currentThreadId });
      setQueueError(null);
      // Stop pauses any pending queue server-side; refresh to show the state.
      await loadBootstrap(true);
    } catch (e) {
      setScopedError('messages', '停止失败，请重试');
    }
  }, [bridge, projectId, currentThreadId, setScopedError, loadBootstrap]);

  const handleModelChange = React.useCallback((modelId: string) => {
    setSelectedModel(modelId);
  }, []);

  const handleComposerAgentChange = React.useCallback((agentId: string) => {
    setComposerAgent(agentId);
    setSelectedModel('');
  }, []);

  const handlePickSuggestion = React.useCallback((prompt: string) => {
    composerRef.current?.setText(prompt);
  }, []);

  /* ----------------------------- scroll --------------------------- */

  const scrollToBottom = React.useCallback((smooth: boolean) => {
    const el = scrollRef.current;
    if (!el) return;
    if (smooth && typeof el.scrollTo === 'function') {
      el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    } else {
      el.scrollTop = el.scrollHeight;
    }
    atBottomRef.current = true;
    setAtBottom(true);
  }, []);

  const handleScroll = React.useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    const bottom = distance < 48;
    atBottomRef.current = bottom;
    setAtBottom((prev) => (prev === bottom ? prev : bottom));

    const isScrolled = el.scrollTop > 10;
    if (scrolledRef.current !== isScrolled) {
      scrolledRef.current = isScrolled;
      setScrolled(isScrolled);
    }
  }, []);

  // Auto-scroll on new messages when the user is already at the bottom.
  React.useEffect(() => {
    if (messages.length === 0) return;
    if (forceScrollRef.current || atBottomRef.current) {
      forceScrollRef.current = false;
      const el = scrollRef.current;
      if (el) el.scrollTop = el.scrollHeight;
    }
  }, [messages]);

  // Keep pinned to bottom on resize while at bottom.
  React.useEffect(() => {
    const el = scrollRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => {
      if (atBottomRef.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  /* ----------------------------- render --------------------------- */

  const showEmpty = !loading && messages.length === 0;
  const showScrollButton = !atBottom && messages.length > 0;

  return (
    <div className="siu-chat-root siu-chat">
      <header className={`siu-chat-header ${scrolled ? 'is-scrolled' : ''}`}>
        <div className="siu-chat-header-left">
          <span className="siu-chat-header-agent">
            <AgentIcon agent={currentAgent} size={22} />
          </span>
          <h1 className="siu-chat-title" title={headerTitle}>
            {headerTitle}
          </h1>
          <span className="siu-chat-model-pill" title={selectedModelLabel}>
            {selectedModelLabel}
          </span>
        </div>

        <div className="siu-chat-header-actions">
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('tasks')}
            title="Open tasks panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M4 6.5l1.8 1.8L9 5M4 12.5l1.8 1.8L9 11M4 18.5l1.8 1.8L9 17M12.5 6.5H20M12.5 12.5H20M12.5 18.5H20" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>任务</span>
          </button>
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('context')}
            title="Open context panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M12 3.5l8 4.2-8 4.2-8-4.2 8-4.2zM4 12l8 4.2 8-4.2M4 16.3l8 4.2 8-4.2" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>Context</span>
          </button>
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('diff')}
            title="Open diff panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M8 6l-4 6 4 6M16 6l4 6-4 6M13.5 4l-3 16" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>Diff</span>
          </button>
        </div>
      </header>

      <div className="siu-chat-body">
        <div
          className="siu-chat-scroll siu-scroll"
          ref={scrollRef}
          onScroll={handleScroll}
        >
          <div className={`siu-chat-column ${showEmpty ? 'is-empty' : ''}`}>
            {loading && messages.length === 0 && (
              <div className="siu-chat-loading">
                <span className="siu-spinner siu-spinner--lg" />
                <span>正在加载对话…</span>
              </div>
            )}

            {!loading && showEmpty && (
              <EmptyState projectName={project?.name} onPick={handlePickSuggestion} />
            )}

            {messages.length > 0 && (
              <MessageList
                messages={messages}
                onOpenThread={onOpenThread}
                onOpenTask={onOpenTask}
              />
            )}

            {error && (
              <div className="siu-chat-error" role="alert">
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
                  <circle cx="12" cy="12" r="8.5" stroke="currentColor" strokeWidth="1.7" />
                  <path d="M12 7.8v5M12 16.1h.01" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
                </svg>
                <span>{error}</span>
                <button
                  type="button"
                  className="siu-chat-error-retry"
                  onClick={() => {
                    void loadMessages();
                    void loadBootstrap();
                  }}
                >
                  重试
                </button>
              </div>
            )}
          </div>
        </div>

        {showScrollButton && (
          <button
            type="button"
            className="siu-scroll-bottom"
            onClick={() => scrollToBottom(true)}
            aria-label="Scroll to bottom"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M12 5v14M6 13l6 6 6-6" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>回到底部</span>
          </button>
        )}
      </div>

      <div className="siu-chat-footer">
        <div className="siu-chat-footer-inner">
          <WorkingStrip workers={workingWorkers} onOpenThread={onOpenThread} />
          <InlineApprovalBar
            items={inlineInboxItems}
            bridge={bridge}
            onAnswered={() => {
              void loadBootstrap(true);
            }}
            onOpenInbox={onOpenInbox}
          />
          <SendQueueTray
            items={displayQueue}
            paused={targetQueue.paused && displayQueue.length > 0}
            busyId={queueBusy.id}
            busyAction={queueBusy.action}
            error={queueError}
            notice={queueNotice}
            onEdit={handleQueueEdit}
            onDiscard={handleQueueDiscard}
            onResend={handleQueueResend}
            onResume={handleResumeQueue}
            onVerify={handleQueueVerify}
          />
          <Composer
            ref={composerRef}
            projectId={projectId}
            threadId={currentThreadId}
            bridge={bridge}
            models={models}
            model={selectedModel}
            onModelChange={handleModelChange}
            agent={currentAgent}
            composerAgent={composerAgent}
            onComposerAgentChange={handleComposerAgentChange}
            working={working}
            steerRequiresConfirm={!targetNativeSteer}
            contextPercent={contextPercent}
            disabled={!bridge}
            onSend={(text, mode, confirmInterrupt) => handleSend(text, mode, confirmInterrupt)}
            onStop={() => void handleStop()}
          />
        </div>
      </div>
    </div>
  );
}

export default ChatView;
