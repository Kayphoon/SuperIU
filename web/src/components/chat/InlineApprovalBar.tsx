import * as React from 'react';
import type { ApiBridge, InboxItem } from '../../api/types';
import './ChatView.css';

export interface InlineApprovalBarProps {
  items: InboxItem[];
  bridge?: ApiBridge;
  onAnswered?: (item: InboxItem) => void;
  onOpenInbox?: () => void;
}

const APPROVE_OPTION = /批准|允许|同意|通过|确认|approve|allow|yes|ok/i;
const REJECT_OPTION = /拒绝|不允许|退回|取消|驳回|deny|reject|no|cancel/i;

const MAX_EXPANDED_ROWS = 4;

function decisionPayload(
  item: InboxItem,
  decision: 'approve' | 'reject',
): { optionIndex?: number; text?: string } {
  const options = item.options ?? [];
  if (decision === 'approve') {
    const idx = options.findIndex((opt) => APPROVE_OPTION.test(opt));
    if (idx >= 0) return { optionIndex: idx };
    if (options.length > 0) return { optionIndex: 0 };
    return { text: '批准' };
  }
  const idx = options.findIndex((opt) => REJECT_OPTION.test(opt));
  if (idx >= 0) return { optionIndex: idx };
  if (options.length > 1) return { optionIndex: 1 };
  return { text: '拒绝' };
}

function kindTone(item: InboxItem): string {
  switch (item.kind) {
    case 'approval':
      return 'amber';
    case 'permission':
      return 'clay';
    case 'question':
      return 'blue';
    default:
      return 'amber';
  }
}

export function InlineApprovalBar({
  items,
  bridge,
  onAnswered,
  onOpenInbox,
}: InlineApprovalBarProps) {
  const [expanded, setExpanded] = React.useState(false);
  const [resolvedIds, setResolvedIds] = React.useState<Set<string>>(() => new Set());
  const [busyId, setBusyId] = React.useState<string | null>(null);
  const [busyDecision, setBusyDecision] = React.useState<'approve' | 'reject' | null>(null);
  const [approvingAll, setApprovingAll] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const mountedRef = React.useRef(true);

  React.useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const visible = React.useMemo(
    () => items.filter((it) => !resolvedIds.has(it.id)),
    [items, resolvedIds],
  );

  // Auto-collapse if the last visible item disappears.
  React.useEffect(() => {
    if (visible.length === 0 && expanded) setExpanded(false);
  }, [visible.length, expanded]);

  const answerOne = React.useCallback(
    async (item: InboxItem, decision: 'approve' | 'reject'): Promise<boolean> => {
      if (!bridge) {
        setError('操作失败，请重试');
        return false;
      }
      const payload = decisionPayload(item, decision);
      try {
        const res = await bridge.answerInbox({ inboxId: item.id, ...payload });
        if (!res || res.ok === false) throw new Error('answer failed');
        if (mountedRef.current) {
          setResolvedIds((prev) => {
            const next = new Set(prev);
            next.add(item.id);
            return next;
          });
          setError(null);
        }
        onAnswered?.(item);
        return true;
      } catch {
        if (mountedRef.current) setError('操作失败，请重试');
        return false;
      }
    },
    [bridge, onAnswered],
  );

  const handleDecision = async (item: InboxItem, decision: 'approve' | 'reject') => {
    if (busyId || approvingAll) return;
    setBusyId(item.id);
    setBusyDecision(decision);
    setError(null);
    try {
      await answerOne(item, decision);
    } finally {
      if (mountedRef.current) {
        setBusyId(null);
        setBusyDecision(null);
      }
    }
  };

  const handleApproveAll = async (e: React.MouseEvent) => {
    e.stopPropagation();
    if (approvingAll || busyId || visible.length === 0) return;
    setApprovingAll(true);
    setError(null);
    try {
      for (const item of visible) {
        const ok = await answerOne(item, 'approve');
        if (!ok) break;
      }
    } finally {
      if (mountedRef.current) setApprovingAll(false);
    }
  };

  if (visible.length === 0) return null;

  const latest = visible[0];
  const avatars = visible.slice(0, 3);
  const shownRows = visible.slice(0, MAX_EXPANDED_ROWS);
  const hasMany = visible.length > 1;
  const headline = `${visible.length} 项待你确认 · 最新：${latest.title}`;

  return (
    <section
      className={`siu-approval-bar ${expanded ? 'is-expanded' : ''}`}
      aria-label="待你拍板的事项"
    >
      <div
        className="siu-approval-row-main"
        onClick={() => setExpanded((v) => !v)}
      >
        <span className="siu-approval-avatars" aria-hidden="true">
          {avatars.map((item, i) => (
            <span
              key={item.id}
              className={`siu-approval-avatar tone-${kindTone(item)}`}
              style={{ zIndex: avatars.length - i }}
            >
              <span className="siu-approval-avatar-dot" />
            </span>
          ))}
        </span>

        <span className="siu-approval-headline" title={latest.detail || latest.title}>
          {headline}
        </span>

        <span className="siu-approval-actions" onClick={(e) => e.stopPropagation()}>
          {hasMany && (
            <button
              type="button"
              className="siu-approval-all-btn"
              onClick={(e) => void handleApproveAll(e)}
              disabled={approvingAll || !!busyId}
              aria-label={`全部批准 ${visible.length} 项`}
            >
              {approvingAll ? '处理中…' : '全部批准'}
            </button>
          )}
          <button
            type="button"
            className="siu-approval-expand-btn"
            onClick={() => setExpanded((v) => !v)}
            aria-expanded={expanded}
            aria-label={expanded ? '收起待审批列表' : '展开待审批列表'}
            title={expanded ? '收起待审批列表' : '展开待审批列表'}
          >
            <svg
              viewBox="0 0 24 24"
              width="15"
              height="15"
              fill="none"
              aria-hidden="true"
              className="siu-approval-chevron"
            >
              <path
                d="M6 9.5l6 6 6-6"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
        </span>
      </div>

      <div className="siu-approval-expand">
        <div className="siu-approval-expand-inner">
          <div className="siu-approval-list" role="list">
            {shownRows.map((item, idx) => {
              const busy = busyId === item.id || approvingAll;
              const resolvingThis = busyId === item.id;
              return (
                <div
                  key={item.id}
                  role="listitem"
                  className="siu-approval-item"
                  style={{
                    transitionDelay: expanded ? `${Math.min(idx, 4) * 40}ms` : '0ms',
                  }}
                >
                  <span className="siu-approval-item-text" title={item.detail || item.title}>
                    {item.title}
                  </span>
                  <span className="siu-approval-item-actions">
                    <button
                      type="button"
                      className="siu-approval-reject"
                      disabled={busy}
                      onClick={() => void handleDecision(item, 'reject')}
                      aria-label={`拒绝：${item.title}`}
                    >
                      {resolvingThis && busyDecision === 'reject' ? '处理中…' : '拒绝'}
                    </button>
                    <button
                      type="button"
                      className="siu-approval-approve"
                      disabled={busy}
                      onClick={() => void handleDecision(item, 'approve')}
                      aria-label={`批准：${item.title}`}
                    >
                      {resolvingThis && busyDecision === 'approve' ? '处理中…' : '批准'}
                    </button>
                  </span>
                </div>
              );
            })}
          </div>

          {onOpenInbox && (
            <button
              type="button"
              className="siu-approval-more"
              onClick={() => onOpenInbox()}
            >
              查看全部 {visible.length} 项
            </button>
          )}

          {error && (
            <div className="siu-approval-error" role="alert">
              {error}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

export default InlineApprovalBar;
