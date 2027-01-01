import * as React from 'react';
import type { DisplayQueueItem } from './sendQueue';
import { queueStateLabel } from './sendQueue';
import './ChatView.css';

export interface SendQueueTrayProps {
  items: DisplayQueueItem[];
  paused: boolean;
  projectHeld?: boolean;
  busyId: string | null;
  busyAction: 'edit' | 'discard' | 'resend' | 'resume' | 'verify' | null;
  error: string | null;
  notice?: string | null;
  onEdit: (id: string, text: string) => Promise<boolean>;
  onDiscard: (id: string) => Promise<boolean>;
  onResend: (id: string) => Promise<boolean>;
  onResume: () => Promise<boolean>;
  onVerify: (id: string) => Promise<boolean>;
  onRemoveLocal: (id: string) => Promise<boolean>;
}

export function SendQueueTray({
  items,
  paused,
  projectHeld,
  busyId,
  busyAction,
  error,
  notice,
  onEdit,
  onDiscard,
  onResend,
  onResume,
  onVerify,
  onRemoveLocal,
}: SendQueueTrayProps) {
  const [editingId, setEditingId] = React.useState<string | null>(null);
  const [editDraft, setEditDraft] = React.useState('');
  const [retryConfirmId, setRetryConfirmId] = React.useState<string | null>(null);
  const inputRef = React.useRef<HTMLTextAreaElement | null>(null);

  React.useEffect(() => {
    if (!editingId) return;
    const t = window.setTimeout(() => {
      inputRef.current?.focus();
      const el = inputRef.current;
      if (el) el.selectionStart = el.selectionEnd = el.value.length;
    }, 0);
    return () => window.clearTimeout(t);
  }, [editingId]);

  // If the item disappears (delivered/discarded elsewhere), leave edit/confirm mode.
  React.useEffect(() => {
    if (editingId && !items.some((it) => it.id === editingId)) {
      setEditingId(null);
      setEditDraft('');
    }
    if (retryConfirmId && !items.some((it) => it.id === retryConfirmId)) {
      setRetryConfirmId(null);
    }
  }, [items, editingId, retryConfirmId]);

  if (items.length === 0 && !paused && !projectHeld && !error && !notice) return null;
  const hasAbsent = items.some((it) => it.state === 'absent');

  const startEdit = (item: DisplayQueueItem) => {
    setEditingId(item.id);
    setRetryConfirmId(null);
    setEditDraft(item.text);
  };

  const cancelEdit = () => {
    setEditingId(null);
    setEditDraft('');
  };

  const saveEdit = async (id: string) => {
    const next = editDraft.trim();
    if (!next) return;
    const ok = await onEdit(id, next);
    if (ok) {
      setEditingId(null);
      setEditDraft('');
    }
  };

  const requestRetry = (item: DisplayQueueItem) => {
    if (item.state === 'uncertain' && retryConfirmId !== item.id) {
      setRetryConfirmId(item.id);
      return;
    }
    setRetryConfirmId(null);
    void onResend(item.id);
  };

  return (
    <section className="siu-queue-tray" aria-label="待发送消息">
      {(items.length > 0 || paused || projectHeld) && (
        <div className="siu-queue-head">
          <span className="siu-queue-title">
            待发消息{items.length > 0 ? ` · ${items.length}` : ''}
          </span>
          {paused && (
            <span className="siu-queue-pause-note">
              {items.length > 0
                ? '已停止，待发消息已暂停，不会自动发送'
                : '已停止，队列已暂停（新到的消息也不会自动发送）'}
            </span>
          )}
          {!paused && projectHeld && (
            <span className="siu-queue-pause-note">
              项目仍处于暂停状态，队列不会自动发送；请先在项目中恢复
            </span>
          )}
          {paused && (
            <button
              type="button"
              className="siu-queue-resume"
              disabled={busyAction === 'resume'}
              onClick={() => void onResume()}
              aria-label="继续发送队列"
            >
              {busyAction === 'resume' ? '继续中…' : '继续发送'}
            </button>
          )}
        </div>
      )}

      {items.length > 0 && (
        <div className="siu-queue-list" role="list">
          {items.map((item, idx) => {
            const editing = editingId === item.id;
            const busy = busyId === item.id;
            const editable =
              item.state !== 'sending' && item.state !== 'absent' && item.state !== 'unknown';
            const canRetry =
              item.state === 'uncertain' || item.state === 'error' || item.state === 'never';
            const canRemoveLocal = item.state === 'absent';
            const canVerify =
              item.state === 'uncertain' || item.state === 'absent' || item.state === 'unknown';
            const confirmingRetry = retryConfirmId === item.id;
            const status = paused && item.state === 'queued'
              ? '已暂停'
              : queueStateLabel(item.state, item.source);
            return (
              <div key={item.id} className="siu-queue-item" role="listitem">
                <span className="siu-queue-index" aria-hidden="true">
                  {idx + 1}
                </span>
                {editing ? (
                  <div className="siu-queue-edit">
                    <textarea
                      ref={inputRef}
                      className="siu-queue-edit-input siu-scroll"
                      value={editDraft}
                      rows={2}
                      onChange={(e) => setEditDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Escape') {
                          e.preventDefault();
                          e.stopPropagation();
                          cancelEdit();
                        } else if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                          e.preventDefault();
                          void saveEdit(item.id);
                        }
                      }}
                      aria-label="编辑待发送消息"
                      disabled={busyAction === 'edit' && busy}
                    />
                    <div className="siu-queue-edit-actions">
                      <button
                        type="button"
                        className="siu-queue-btn"
                        disabled={busyAction === 'edit' && busy}
                        onClick={() => void saveEdit(item.id)}
                        aria-label="保存待发送消息"
                      >
                        {busyAction === 'edit' && busy ? '保存中…' : '保存'}
                      </button>
                      <button
                        type="button"
                        className="siu-queue-btn"
                        disabled={busyAction === 'edit' && busy}
                        onClick={cancelEdit}
                        aria-label="放弃编辑待发送消息"
                      >
                        取消
                      </button>
                    </div>
                  </div>
                ) : (
                  <>
                    <div className="siu-queue-main">
                      <span className="siu-queue-text" title={item.text}>
                        {item.text}
                      </span>
                      <span className={`siu-queue-state is-${item.state}`} title={item.error || status}>
                        {busy && busyAction === 'discard'
                          ? '撤回中…'
                          : busy && busyAction === 'resend'
                            ? '重试中…'
                            : status}
                      </span>
                    </div>
                    {confirmingRetry ? (
                      <div className="siu-queue-retry-confirm" role="alert">
                        <span className="siu-queue-retry-note">
                          未确认此前是否已送达，重试可能重复；请先核对对话。
                        </span>
                        <button
                          type="button"
                          className="siu-queue-btn"
                          onClick={() => setRetryConfirmId(null)}
                          aria-label="取消重试待发消息"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          className="siu-queue-btn is-primary"
                          disabled={busy}
                          onClick={() => requestRetry(item)}
                          aria-label={`确认重试发送：${item.text.slice(0, 24)}`}
                        >
                          确认重试
                        </button>
                      </div>
                    ) : (
                      <div className="siu-queue-actions">
                        {canVerify && (
                          <button
                            type="button"
                            className="siu-queue-btn"
                            disabled={busy}
                            onClick={() => void onVerify(item.id)}
                            aria-label={`核实消息状态：${item.text.slice(0, 24)}`}
                          >
                            {busy && busyAction === 'verify' ? '核实中…' : '核实'}
                          </button>
                        )}
                        {canRemoveLocal && (
                          <button
                            type="button"
                            className="siu-queue-btn is-primary"
                            disabled={busy}
                            title="仅从本地列表移除，不执行服务端撤回，也不撤销已送达的内容"
                            onClick={() => void onRemoveLocal(item.id)}
                            aria-label={`仅本地移除（不撤销已送达内容）：${item.text.slice(0, 24)}`}
                          >
                            仅本地移除
                          </button>
                        )}
                        {canRetry && (
                          <button
                            type="button"
                            className="siu-queue-btn is-primary"
                            disabled={busy}
                            onClick={() => requestRetry(item)}
                            aria-label={`重试发送：${item.text.slice(0, 24)}`}
                          >
                            {busy && busyAction === 'resend' ? '重试中…' : '重试'}
                          </button>
                        )}
                        {editable && (
                          <button
                            type="button"
                            className="siu-queue-btn"
                            disabled={busy}
                            onClick={() => startEdit(item)}
                            aria-label={`编辑待发送消息：${item.text.slice(0, 24)}`}
                          >
                            编辑
                          </button>
                        )}
                        {editable && (
                          <button
                            type="button"
                            className="siu-queue-btn"
                            disabled={busy}
                            onClick={() => void onDiscard(item.id)}
                            aria-label={`撤回待发送消息：${item.text.slice(0, 24)}`}
                          >
                            {busy && busyAction === 'discard' ? '撤回中…' : '撤回'}
                          </button>
                        )}
                      </div>
                    )}
                  </>
                )}
              </div>
            );
          })}
        </div>
      )}

      {hasAbsent && (
        <div className="siu-queue-notice" role="status">
          部分消息因回执历史不完整无法确认状态，系统不会自动重试或删除；「仅本地移除」只清理本地列表，不会撤销已送达内容。
        </div>
      )}
      {notice && (
        <div className="siu-queue-notice" role="status">
          {notice}
        </div>
      )}
      {error && (
        <div className="siu-queue-error" role="alert">
          {error}
        </div>
      )}
    </section>
  );
}

export default SendQueueTray;
