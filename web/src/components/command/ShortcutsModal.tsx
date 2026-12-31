import React, { useEffect, useRef } from 'react';
import './CommandPalette.css';

export interface ShortcutsModalProps {
  open: boolean;
  onClose: () => void;
}

interface ShortcutRow {
  label: string;
  keys: string[][];
  note?: string;
}

interface ShortcutGroup {
  title: string;
  rows: ShortcutRow[];
}

const SHORTCUT_GROUPS: ShortcutGroup[] = [
  {
    title: '全局',
    rows: [
      {
        label: '打开命令面板',
        keys: [
          ['⌘', 'K'],
          ['Ctrl', 'K'],
        ],
        note: '搜索项目、会话或直接输入命令',
      },
      {
        label: '切换右侧面板',
        keys: [
          ['⌘', 'J'],
          ['Ctrl', 'J'],
        ],
        note: '任务 / Context / Diff 面板',
      },
      {
        label: '切换侧栏',
        keys: [
          ['⌘', 'B'],
          ['Ctrl', 'B'],
        ],
      },
      {
        label: '关闭当前浮层',
        keys: [['Esc']],
      },
      {
        label: '打开快捷键帮助',
        keys: [['?']],
        note: '不在输入框内时生效',
      },
    ],
  },
  {
    title: '命令面板',
    rows: [
      {
        label: '移动高亮项',
        keys: [['↑'], ['↓']],
      },
      {
        label: '打开选中项',
        keys: [['↵'], ['Enter']],
      },
      {
        label: '在输入框与列表间切换焦点',
        keys: [['Tab']],
      },
      {
        label: '新建需求',
        keys: [['⌘', 'K']],
        note: '打开命令面板后选择「新建需求」',
      },
    ],
  },
  {
    title: '对话输入',
    rows: [
      {
        label: '发送消息',
        keys: [['Enter']],
      },
      {
        label: '换行',
        keys: [['Shift', 'Enter']],
      },
    ],
  },
];

function KeyboardIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="siu-icon"
    >
      <rect x="2.5" y="5" width="19" height="14" rx="3" />
      <path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M10 13h.01M14 13h.01M18 13h.01M8 16.5h8" />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className="siu-icon"
    >
      <path d="M6 6l12 12M18 6 6 18" />
    </svg>
  );
}

export function ShortcutsModal({ open, onClose }: ShortcutsModalProps) {
  const panelRef = useRef<HTMLDivElement>(null);
  const closeBtnRef = useRef<HTMLButtonElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    const previousActive = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const focusTimer = window.setTimeout(() => closeBtnRef.current?.focus(), 0);

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        onCloseRef.current();
        return;
      }
      if (event.key === 'Tab') {
        // Only one focusable control lives in this modal: keep Tab trapped on it.
        event.preventDefault();
        closeBtnRef.current?.focus();
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.clearTimeout(focusTimer);
      window.removeEventListener('keydown', handleKeyDown);
      previousActive?.focus?.();
    };
  }, [open]);

  if (!open) return null;

  const handleBackdropMouseDown = (event: React.MouseEvent<HTMLDivElement>) => {
    if (event.target === event.currentTarget) {
      onClose();
    }
  };

  return (
    <div
      className="siu-cmd-overlay siu-shortcuts-overlay"
      role="presentation"
      onMouseDown={handleBackdropMouseDown}
    >
      <div
        ref={panelRef}
        className="siu-cmd-panel siu-shortcuts-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="siu-shortcuts-title"
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="siu-shortcuts-header">
          <span className="siu-shortcuts-icon">
            <KeyboardIcon />
          </span>
          <div className="siu-shortcuts-title-wrap">
            <h2 id="siu-shortcuts-title" className="siu-shortcuts-title">
              键盘快捷键
            </h2>
            <p className="siu-shortcuts-subtitle">SuperIU WebUI 全局操作速查</p>
          </div>
          <button
            ref={closeBtnRef}
            type="button"
            className="siu-shortcuts-close"
            onClick={onClose}
            aria-label="关闭快捷键帮助"
          >
            <CloseIcon />
          </button>
        </div>

        <div className="siu-shortcuts-body">
          {SHORTCUT_GROUPS.map((group) => (
            <section className="siu-shortcuts-group" key={group.title}>
              <h3 className="siu-shortcuts-group-title">{group.title}</h3>
              {group.rows.map((row) => (
                <div className="siu-shortcuts-row" key={row.label}>
                  <div className="siu-shortcuts-label-wrap">
                    <span className="siu-shortcuts-label">{row.label}</span>
                    {row.note ? <span className="siu-shortcuts-note">{row.note}</span> : null}
                  </div>
                  <div className="siu-shortcuts-keys">
                    {row.keys.map((combo, comboIndex) => (
                      <React.Fragment key={combo.join('+')}>
                        {comboIndex > 0 ? <span className="siu-shortcut-or">/</span> : null}
                        <span className="siu-shortcut-combo">
                          {combo.map((key, keyIndex) => (
                            <React.Fragment key={`${key}-${keyIndex}`}>
                              {keyIndex > 0 ? <span className="siu-shortcut-plus">+</span> : null}
                              <kbd className="siu-kbd">{key}</kbd>
                            </React.Fragment>
                          ))}
                        </span>
                      </React.Fragment>
                    ))}
                  </div>
                </div>
              ))}
            </section>
          ))}
        </div>

        <div className="siu-shortcuts-footer">
          <span>
            按 <kbd className="siu-kbd">Esc</kbd> 或点击遮罩关闭
          </span>
          <span className="siu-shortcuts-brand">SuperIU</span>
        </div>
      </div>
    </div>
  );
}
