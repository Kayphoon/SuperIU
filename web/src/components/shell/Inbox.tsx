import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type { ApiBridge, BootstrapData, InboxItem } from '../../api/types';
import { cx, formatRelative, resolveBridge } from './AgentIcon';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export interface InboxProps {
  bridge?: ApiBridge;
  onOpenThread?: (projectId: string, threadId: string) => void;
  /** Called after an item was answered so the host can refresh its state. */
  onAnswered?: (item: InboxItem, payload: { optionIndex?: number; text?: string }) => void;
  /** Show per-item inline quick actions (default true). */
  quickActions?: boolean;
}

const APPROVE_OPTION = /批准|允许|同意|通过|确认|approve|allow|yes|ok/i;
const REJECT_OPTION = /拒绝|不允许|退回|取消|驳回|deny|reject|no|cancel/i;

function decisionInfo(item: InboxItem): {
  decision: boolean;
  approveIndex?: number;
  rejectIndex?: number;
} {
  const options = item.options ?? [];
  const approveIndex = options.findIndex((opt) => APPROVE_OPTION.test(opt));
  const rejectIndex = options.findIndex((opt) => REJECT_OPTION.test(opt));
  const decision =
    item.kind === 'approval' ||
    item.kind === 'permission' ||
    approveIndex >= 0 ||
    rejectIndex >= 0;
  return {
    decision,
    approveIndex: approveIndex >= 0 ? approveIndex : undefined,
    rejectIndex: rejectIndex >= 0 ? rejectIndex : undefined,
  };
}

type KindFilter = 'all' | InboxItem['kind'];

const KIND_META: Record<InboxItem['kind'], { label: string; tone: string }> = {
  question: { label: '问题', tone: 'blue' },
  approval: { label: '审批', tone: 'amber' },
  permission: { label: '权限', tone: 'purple' },
  review: { label: '复核', tone: 'green' },
  error: { label: '错误', tone: 'red' },
};

const KIND_ORDER: InboxItem['kind'][] = ['question', 'approval', 'permission', 'review', 'error'];

function kindMeta(kind: InboxItem['kind']) {
  return KIND_META[kind] ?? { label: kind, tone: 'blue' };
}

export function Inbox({ bridge, onOpenThread, onAnswered, quickActions = true }: InboxProps) {
  const [boot, setBoot] = useState<BootstrapData | null>(null);
  const [items, setItems] = useState<InboxItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [kindFilter, setKindFilter] = useState<KindFilter>('all');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [reply, setReply] = useState('');
  const [answering, setAnswering] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [toast, setToast] = useState<string | null>(null);
  const [quickOpenId, setQuickOpenId] = useState<string | null>(null);
  const [quickText, setQuickText] = useState('');
  const [quickBusyId, setQuickBusyId] = useState<string | null>(null);
  const [quickError, setQuickError] = useState<{ id: string; message: string } | null>(null);
  const mountedRef = useRef(true);
  const bootSeqRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const load = useCallback(
    async (silent = false) => {
      const b = resolveBridge(bridge);
      if (!b) {
        if (mountedRef.current) {
          setLoading(false);
          setError('未连接 SuperIU 后端');
        }
        return;
      }
      const pending = fetchVisibleBootstrap(b);
      if (!pending) return;
      const req = ++bootSeqRef.current;
      try {
        const data = await pending;
        if (!mountedRef.current || req !== bootSeqRef.current || isPageHidden()) return;
        setBoot(data);
        setItems(data.inbox);
        setError(null);
      } catch (e) {
        if (mountedRef.current && !silent && req === bootSeqRef.current && !isPageHidden()) {
          setError(e instanceof Error ? e.message : '加载待拍板事项失败');
        }
      } finally {
        if (mountedRef.current && req === bootSeqRef.current && !isPageHidden()) setLoading(false);
      }
    },
    [bridge],
  );

  useEffect(() => {
    setLoading(true);
    void load();
    const b = resolveBridge(bridge);
    if (!b) return;
    const off = b.onEvent((ev) => {
      if (isPageHidden()) return;
      if (ev.type === 'inbox') {
        setItems(ev.items);
      } else if (ev.type === 'snapshot' || ev.type === 'threads') {
        void load(true);
      }
    });
    let timer: number | undefined;
    const stopTimer = () => {
      if (timer !== undefined) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };
    const startTimer = () => {
      if (timer !== undefined || isPageHidden()) return;
      timer = window.setInterval(() => {
        if (!isPageHidden()) void load(true);
      }, 5000);
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          bootSeqRef.current += 1;
          stopTimer();
        } else {
          startTimer();
          void load(true);
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        void load(true);
      }
    });
    startTimer();
    return () => {
      off();
      stopTimer();
      unsubLifecycle();
    };
  }, [bridge, load]);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 2600);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const projectById = useMemo(() => {
    const map = new Map<string, BootstrapData['projects'][number]>();
    for (const p of boot?.projects ?? []) map.set(p.id, p);
    return map;
  }, [boot]);

  const threadById = useMemo(() => {
    const map = new Map<string, BootstrapData['threads'][number]>();
    for (const t of boot?.threads ?? []) map.set(t.id, t);
    return map;
  }, [boot]);

  const counts = useMemo(() => {
    const map = new Map<KindFilter, number>();
    map.set('all', items.length);
    for (const k of KIND_ORDER) map.set(k, items.filter((i) => i.kind === k).length);
    return map;
  }, [items]);

  const filtered = useMemo(
    () => (kindFilter === 'all' ? items : items.filter((i) => i.kind === kindFilter)),
    [items, kindFilter],
  );

  const selectedItem = useMemo(() => {
    if (filtered.length === 0) return null;
    return filtered.find((i) => i.id === selectedId) ?? filtered[0];
  }, [filtered, selectedId]);

  useEffect(() => {
    setReply('');
    setSubmitError(null);
  }, [selectedItem?.id]);

  const submitAnswerFor = async (
    item: InboxItem,
    payload: { optionIndex?: number; text?: string },
  ): Promise<boolean> => {
    const b = resolveBridge(bridge);
    if (!b) {
      setSubmitError('未连接 SuperIU 后端');
      setQuickError({ id: item.id, message: '未连接 SuperIU 后端' });
      return false;
    }
    setAnswering(true);
    setQuickBusyId(item.id);
    setSubmitError(null);
    setQuickError(null);
    try {
      let ok = false;
      try {
        const res = await b.answerInbox({ inboxId: item.id, ...payload });
        ok = !!res?.ok;
      } catch {
        ok = false;
      }
      // Items without a live terminal ask (or older bridges) still accept a
      // free-text reply by sending it straight to the source thread.
      if (!ok && payload.text && item.threadId) {
        try {
          const res = await b.sendMessage({
            projectId: item.projectId,
            threadId: item.threadId,
            text: payload.text,
          });
          ok = !!res?.ok;
        } catch {
          ok = false;
        }
      }
      if (!ok) throw new Error('提交失败，请稍后重试');
      setItems((prev) => prev.filter((it) => it.id !== item.id));
      setReply('');
      if (quickOpenId === item.id) {
        setQuickOpenId(null);
        setQuickText('');
      }
      setToast('已提交，已从待拍板列表移除');
      onAnswered?.(item, payload);
      if (mountedRef.current) void load(true);
      return true;
    } catch (e) {
      const message = e instanceof Error ? e.message : '提交失败，请稍后重试';
      setSubmitError(message);
      setQuickError({ id: item.id, message });
      return false;
    } finally {
      if (mountedRef.current) {
        setAnswering(false);
        setQuickBusyId(null);
      }
    }
  };

  const submitAnswer = async (payload: { optionIndex?: number; text?: string }) => {
    if (!selectedItem || answering) return;
    await submitAnswerFor(selectedItem, payload);
  };

  const quickDecision = async (item: InboxItem, decision: 'approve' | 'reject') => {
    if (quickBusyId === item.id) return;
    const info = decisionInfo(item);
    const options = item.options ?? [];
    if (decision === 'approve') {
      const idx = info.approveIndex ?? (options.length > 0 ? 0 : undefined);
      if (idx !== undefined) {
        await submitAnswerFor(item, { optionIndex: idx });
      } else {
        await submitAnswerFor(item, { text: '批准' });
      }
      return;
    }
    const idx = info.rejectIndex ?? (options.length > 1 ? 1 : undefined);
    if (idx !== undefined) {
      await submitAnswerFor(item, { optionIndex: idx });
    } else {
      await submitAnswerFor(item, { text: '拒绝' });
    }
  };

  const handleQuickReply = async (e: FormEvent<HTMLFormElement>, item: InboxItem) => {
    e.preventDefault();
    const text = quickText.trim();
    if (!text || quickBusyId === item.id) return;
    const ok = await submitAnswerFor(item, { text });
    if (ok) setQuickText('');
  };

  const handleFreeText = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const text = reply.trim();
    if (!text) return;
    void submitAnswer({ text });
  };

  const activeProject = selectedItem ? projectById.get(selectedItem.projectId) : undefined;
  const activeThread = selectedItem?.threadId ? threadById.get(selectedItem.threadId) : undefined;
  const threadTitle = selectedItem?.threadTitle ?? activeThread?.title;

  return (
    <section className="siu-inbox" aria-label="待你拍板">
      <header className="siu-inbox-head">
        <div className="siu-inbox-title-row">
          <div className="siu-inbox-title-wrap">
            <h2>待你拍板</h2>
            <span className="siu-inbox-count-badge">{items.length}</span>
            <span className="siu-inbox-sub">主对话与子线程的待办决策集中在这里</span>
          </div>
        </div>
        <div className="siu-inbox-filters" role="group" aria-label="按类型筛选">
          <button
            type="button"
            className={cx('siu-filter-chip', kindFilter === 'all' && 'is-active')}
            aria-pressed={kindFilter === 'all'}
            onClick={() => setKindFilter('all')}
          >
            全部
            <span className="siu-filter-count">{counts.get('all') ?? 0}</span>
          </button>
          {KIND_ORDER.map((kind) => {
            const meta = kindMeta(kind);
            return (
              <button
                key={kind}
                type="button"
                className={cx('siu-filter-chip', kindFilter === kind && 'is-active')}
                aria-pressed={kindFilter === kind}
                onClick={() => setKindFilter(kind)}
              >
                {meta.label}
                <span className="siu-filter-count">{counts.get(kind) ?? 0}</span>
              </button>
            );
          })}
        </div>
      </header>

      {loading && items.length === 0 ? (
        <div className="siu-inbox-empty">
          <span className="siu-inbox-empty-icon" aria-hidden="true">
            ⋯
          </span>
          <div className="siu-inbox-empty-title">正在加载待拍板事项…</div>
        </div>
      ) : error && items.length === 0 ? (
        <div className="siu-inbox-empty">
          <span className="siu-inbox-empty-icon" aria-hidden="true">
            !
          </span>
          <div className="siu-inbox-empty-title">{error}</div>
          <button type="button" className="siu-btn siu-btn-sm" onClick={() => void load()}>
            重试
          </button>
        </div>
      ) : items.length === 0 ? (
        <div className="siu-inbox-empty">
          <span className="siu-inbox-empty-icon" aria-hidden="true">
            ✓
          </span>
          <div className="siu-inbox-empty-title">全部处理完了，没有需要你拍板的事</div>
          <div className="siu-inbox-empty-sub">新的问题、审批或权限请求会出现在这里。</div>
        </div>
      ) : (
        <div className="siu-inbox-body">
          <div className="siu-inbox-list" role="list">
            {filtered.length === 0 ? (
              <div className="siu-inbox-list-empty">
                <p>当前类型下没有待拍板事项</p>
                <button type="button" className="siu-btn siu-btn-sm" onClick={() => setKindFilter('all')}>
                  查看全部
                </button>
              </div>
            ) : (
              filtered.map((item) => {
                const meta = kindMeta(item.kind);
                const project = projectById.get(item.projectId);
                const active = selectedItem?.id === item.id;
                const decision = decisionInfo(item);
                const quickOpen = quickOpenId === item.id;
                const quickBusy = quickBusyId === item.id;
                return (
                  <div
                    key={item.id}
                    role="listitem"
                    className={cx('siu-inbox-item', active && 'is-active')}
                  >
                    <button
                      type="button"
                      className={cx('siu-inbox-card', active && 'is-active')}
                      onClick={() => setSelectedId(item.id)}
                      aria-current={active}
                    >
                      <div className="siu-inbox-card-top">
                        <span className={cx('siu-kind-badge', `tone-${meta.tone}`)}>{meta.label}</span>
                        <span className="siu-inbox-card-time">{formatRelative(item.createdAt)}</span>
                      </div>
                      <div className="siu-inbox-card-title">{item.title}</div>
                      <div className="siu-inbox-card-source">
                        {project && <span className="siu-project-color siu-project-color-sm" style={{ background: project.color || 'var(--siu-muted, #71717a)' }} />}
                        <span>{project?.name ?? item.projectId}</span>
                        {item.threadTitle && (
                          <>
                            <span className="siu-dot-sep">·</span>
                            <span className="siu-inbox-card-thread">{item.threadTitle}</span>
                          </>
                        )}
                      </div>
                    </button>
                    {quickActions && (
                      <div className="siu-inbox-quick">
                        {decision.decision && (
                          <>
                            <button
                              type="button"
                              className="siu-quick-btn is-approve"
                              disabled={quickBusy}
                              onClick={() => void quickDecision(item, 'approve')}
                            >
                              {quickBusy ? '提交中…' : '批准'}
                            </button>
                            <button
                              type="button"
                              className="siu-quick-btn is-reject"
                              disabled={quickBusy}
                              onClick={() => void quickDecision(item, 'reject')}
                            >
                              拒绝
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          className="siu-quick-btn"
                          aria-expanded={quickOpen}
                          onClick={() => {
                            setQuickOpenId((prev) => (prev === item.id ? null : item.id));
                            setQuickText('');
                            setQuickError(null);
                          }}
                        >
                          {quickOpen ? '收起回复' : decision.decision ? '回复…' : '快速回复'}
                        </button>
                      </div>
                    )}
                    {quickActions && quickOpen && (
                      <form
                        className="siu-inbox-quick-form"
                        onSubmit={(e) => void handleQuickReply(e, item)}
                      >
                        <textarea
                          value={quickText}
                          onChange={(e) => setQuickText(e.target.value)}
                          placeholder={`回复到 ${item.threadTitle || item.threadId || '对应线程'}…`}
                          rows={2}
                          aria-label={`快速回复 ${item.title}`}
                          disabled={quickBusy}
                          autoFocus
                        />
                        {quickError?.id === item.id && (
                          <div className="siu-inline-error">{quickError.message}</div>
                        )}
                        <div className="siu-inbox-quick-form-actions">
                          <button
                            type="button"
                            className="siu-btn siu-btn-sm"
                            disabled={quickBusy}
                            onClick={() => {
                              setQuickOpenId(null);
                              setQuickText('');
                              setQuickError(null);
                            }}
                          >
                            收起回复
                          </button>
                          <button
                            type="submit"
                            className="siu-btn siu-btn-sm siu-btn-primary"
                            disabled={!quickText.trim() || quickBusy}
                          >
                            {quickBusy ? '发送中…' : '发送回复'}
                          </button>
                        </div>
                      </form>
                    )}
                  </div>
                );
              })
            )}
          </div>

          <div className="siu-inbox-detail">
            {selectedItem ? (
              <>
                <div className="siu-inbox-detail-top">
                  <span className={cx('siu-kind-badge', `tone-${kindMeta(selectedItem.kind).tone}`)}>
                    {kindMeta(selectedItem.kind).label}
                  </span>
                  <span className="siu-inbox-detail-time">{formatRelative(selectedItem.createdAt)}</span>
                </div>
                <h3 className="siu-inbox-detail-title">{selectedItem.title}</h3>
                {selectedItem.detail && <p className="siu-inbox-detail-text">{selectedItem.detail}</p>}

                <div className="siu-inbox-source-box">
                  <span className="siu-inbox-source-label">来源线程</span>
                  {activeProject && (
                    <span className="siu-inbox-source-project">
                      <span
                        className="siu-project-color siu-project-color-sm"
                        style={{ background: activeProject.color || 'var(--siu-muted, #71717a)' }}
                      />
                      {activeProject.name}
                    </span>
                  )}
                  {selectedItem.threadId && (
                    <span className="siu-inbox-source-thread">
                      {threadTitle ?? selectedItem.threadId}
                    </span>
                  )}
                  {selectedItem.threadId && onOpenThread && (
                    <button
                      type="button"
                      className="siu-link-btn"
                      onClick={() => onOpenThread(selectedItem.projectId, selectedItem.threadId as string)}
                    >
                      打开线程 ↗
                    </button>
                  )}
                </div>

                {selectedItem.options && selectedItem.options.length > 0 && (
                  <div className="siu-inbox-options">
                    <div className="siu-inbox-section-label">选择处理方式</div>
                    {selectedItem.options.map((opt, idx) => (
                      <button
                        key={`${idx}-${opt}`}
                        type="button"
                        className="siu-option-btn"
                        disabled={answering}
                        onClick={() => void submitAnswer({ optionIndex: idx })}
                      >
                        <span className="siu-option-index">{idx + 1}</span>
                        <span className="siu-option-text">{opt}</span>
                      </button>
                    ))}
                  </div>
                )}

                <form className="siu-inbox-reply" onSubmit={handleFreeText}>
                  <div className="siu-inbox-section-label">或者直接回复</div>
                  <textarea
                    value={reply}
                    onChange={(e) => setReply(e.target.value)}
                    placeholder="写下你的决定或补充说明…"
                    rows={3}
                    aria-label="自由文本回复"
                    disabled={answering}
                  />
                  <div className="siu-inbox-reply-actions">
                    {submitError ? <span className="siu-inline-error">{submitError}</span> : <span />}
                    <button
                      type="submit"
                      className="siu-btn siu-btn-primary siu-btn-sm"
                      disabled={!reply.trim() || answering}
                    >
                      {answering ? '提交中…' : '发送回复'}
                    </button>
                  </div>
                </form>
              </>
            ) : (
              <div className="siu-inbox-detail-empty">从左侧选择一条待拍板事项</div>
            )}
          </div>
        </div>
      )}

      {toast && (
        <div className="siu-toast" role="status">
          {toast}
        </div>
      )}
    </section>
  );
}

export default Inbox;
