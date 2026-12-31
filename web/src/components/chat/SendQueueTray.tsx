import * as React from 'react';
import type { DisplayQueueItem } from './sendQueue';
import { queueStateLabel } from './sendQueue';
import './ChatView.css';

export interface SendQueueTrayProps {
  items: DisplayQueueItem[];
  paused: boolean;
  busyId: string | null;
  busyAction: 'edit' | 'discard' | 'resend' | 'resume' | 'verify' | null;
  error: string | null;
  onEdit: (id: string, text: string) => Promise<boolean>;
  onDiscard: (id: string) => Promise<boolean>;
  onResend: (id: string) => Promise<boolean>;
  onResume: () => Promise<boolean>;
  onVerify: (id: string) => Promise<boolean>;
}

export function SendQueueTray({
  items,
  paused,
  busyId,
  busyAction,
  error,
  onEdit,
  onDiscard,
  onResend,
  onResume,
  onVerify,
}: SendQueueTrayProps) {
  const [editingId, setEditingId] = React.useState<string | null>(null);
  const [editDraft, setEditDraft] = React.useState('');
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

  // If the item disappears (delivered/discarded elsewhere), leave edit mode.
  React.useEffect(() => {
    if (editingId && !items.some((it) => it.id === editingId)) {
      setEditingId(null);
      setEditDraft('');
    }
  }, [items, editingId]);

  if (items.length === 0 && !paused) return null;

  const startEdit = (item: DisplayQueueItem) => {
    setEditingId(item.id);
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

  return (
    <section className="siu-queue-tray" aria-label="待发送消息">
      <div className="siu-queue-head">
        <span className="siu-queue-title">
          待发消息{items.length > 0 ? ` · ${items.length}` : ''}
        </span>
        {paused && items.length > 0 && (
          <span className="siu-queue-pause-note">已停止，待发消息已暂停，不会自动发送</span>
        )}
        {paused && items.length > 0 && (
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

      {items.length > 0 && (
        <div className="siu-queue-list" role="list">
          {items.map((item, idx) => {
            const editing = editingId === item.id;
            const busy = busyId === item.id;
            const editable = item.state !== 'sending';
            const canRetry = item.state === 'uncertain' || item.state === 'error';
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
                    <div className="siu-queue-actions">
                      {item.source === 'local' && item.state === 'uncertain' && (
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
                      {canRetry && (
                        <button
                          type="button"
                          className="siu-queue-btn is-primary"
                          disabled={busy}
                          onClick={() => void onResend(item.id)}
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
                  </>
                )}
              </div>
            );
          })}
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
