import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type { ApiBridge, BootstrapData, InboxItem } from '../../api/types';
import { cx, formatRelative, resolveBridge } from './AgentIcon';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export interface InboxProps {
  bridge?: ApiBridge;
  onOpenThread?: (projectId: string, threadId: string) => void;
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

export function Inbox({ bridge, onOpenThread }: InboxProps) {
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
  const mountedRef = useRef(true);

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
      try {
        const data = await b.getBootstrap();
        if (!mountedRef.current) return;
        setBoot(data);
        setItems(data.inbox);
        setError(null);
      } catch (e) {
        if (mountedRef.current && !silent) {
          setError(e instanceof Error ? e.message : '加载待拍板事项失败');
        }
      } finally {
        if (mountedRef.current) setLoading(false);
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
      if (ev.type === 'inbox') {
        setItems(ev.items);
      } else if (ev.type === 'snapshot' || ev.type === 'threads') {
        void load(true);
      }
    });
    const timer = window.setInterval(() => {
      void load(true);
    }, 5000);
    return () => {
      off();
      window.clearInterval(timer);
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

  const submitAnswer = async (payload: { optionIndex?: number; text?: string }) => {
    if (!selectedItem || answering) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setSubmitError('未连接 SuperIU 后端');
      return;
    }
    setAnswering(true);
    setSubmitError(null);
    try {
      const res = await b.answerInbox({ inboxId: selectedItem.id, ...payload });
      if (!res.ok) throw new Error('提交失败，请稍后重试');
      setItems((prev) => prev.filter((it) => it.id !== selectedItem.id));
      setReply('');
      setToast('已提交，已从待拍板列表移除');
      if (mountedRef.current) void load(true);
    } catch (e) {
      setSubmitError(e instanceof Error ? e.message : '提交失败，请稍后重试');
    } finally {
      if (mountedRef.current) setAnswering(false);
    }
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
                return (
                  <button
                    key={item.id}
                    type="button"
                    role="listitem"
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
