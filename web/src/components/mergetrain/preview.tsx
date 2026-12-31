import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { MergeTrainView } from './MergeTrainView';
import '../../styles/alma-theme.css';

type Theme = 'dark' | 'light';

function readThemeFromUrl(): Theme {
  try {
    const params = new URLSearchParams(window.location.search);
    const t = params.get('theme');
    if (t === 'light' || t === 'dark') return t;
  } catch {
    // ignore
  }
  return 'dark';
}

function readCompactFromUrl(): boolean {
  try {
    return new URLSearchParams(window.location.search).get('compact') === '1';
  } catch {
    return false;
  }
}

const PREVIEW_CSS = `
  html, body, #root { min-height: 100%; }
  body {
    margin: 0;
    background: var(--background, #f4f4f6);
    color: var(--foreground, #1c1c21);
    font-family: var(--font-sans, ui-sans-serif, -apple-system, sans-serif);
    -webkit-font-smoothing: antialiased;
  }
  .siu-mt-preview-page {
    max-width: 1120px;
    margin: 0 auto;
    padding: 24px 20px 36px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .siu-mt-preview-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: 10px;
  }
  .siu-mt-preview-title {
    margin: 0;
    font-size: 17px;
    font-weight: 650;
    letter-spacing: -0.01em;
  }
  .siu-mt-preview-sub {
    margin: 4px 0 0;
    max-width: 720px;
    color: var(--muted-foreground, #85858d);
    font-size: 12px;
    line-height: 1.5;
  }
  .siu-mt-preview-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .siu-mt-preview-btn {
    display: inline-flex;
    align-items: center;
    height: 28px;
    padding: 0 10px;
    border: 1px solid var(--border, #e3e3e8);
    border-radius: var(--radius-md, 8px);
    background: var(--card, #ffffff);
    color: var(--foreground, #1c1c21);
    font-family: inherit;
    font-size: 12px;
    font-weight: 550;
    cursor: pointer;
  }
  .siu-mt-preview-btn:hover { background: var(--accent, #e9e9ee); }
  .siu-mt-preview-btn.is-active {
    border-color: var(--primary, #45474e);
    background: var(--primary, #45474e);
    color: var(--primary-foreground, #ffffff);
  }
  .siu-mt-preview-stage {
    display: flex;
    justify-content: flex-start;
    min-width: 0;
  }
  .siu-mt-preview-frame {
    width: 100%;
    min-width: 0;
    transition: max-width 0.2s ease;
  }
  .siu-mt-preview-frame.is-narrow { max-width: 420px; }
  .siu-mt-preview-event {
    padding: 7px 10px;
    border: 1px dashed var(--border, #e3e3e8);
    border-radius: var(--radius-md, 8px);
    background: var(--muted, #f1f1f4);
    color: var(--muted-foreground, #85858d);
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: 11px;
    overflow-wrap: anywhere;
  }
`;

function PreviewApp() {
  const [theme, setTheme] = useState<Theme>(readThemeFromUrl);
  const [compact, setCompact] = useState<boolean>(readCompactFromUrl);
  const [narrow, setNarrow] = useState(false);
  const [eventText, setEventText] = useState('尚未触发 onOpenThread / onClose 回调');

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  const toggleTheme = () => {
    const next: Theme = theme === 'dark' ? 'light' : 'dark';
    setTheme(next);
    try {
      const url = new URL(window.location.href);
      url.searchParams.set('theme', next);
      window.history.replaceState(null, '', url.toString());
    } catch {
      // ignore
    }
  };

  const toggleCompact = () => {
    setCompact((prev) => {
      const next = !prev;
      try {
        const url = new URL(window.location.href);
        if (next) url.searchParams.set('compact', '1');
        else url.searchParams.delete('compact');
        window.history.replaceState(null, '', url.toString());
      } catch {
        // ignore
      }
      return next;
    });
  };

  return (
    <>
      <style>{PREVIEW_CSS}</style>
      <div className="siu-mt-preview-page">
        <div className="siu-mt-preview-head">
          <div>
            <h1 className="siu-mt-preview-title">合并班车 Merge Train · 独立预览</h1>
            <p className="siu-mt-preview-sub">
              独立面板预览页。通过 /api/mergeTrainStatus 与 /api/mergeTrainAction
              对接后端；接口不可用时自动回退演示数据。每 5 秒轮询一次，页面隐藏时暂停。
            </p>
          </div>
          <div className="siu-mt-preview-toolbar">
            <button type="button" className="siu-mt-preview-btn" onClick={toggleTheme}>
              切换到{theme === 'dark' ? '浅色' : '深色'}主题
            </button>
            <button
              type="button"
              className={`siu-mt-preview-btn${compact ? ' is-active' : ''}`}
              onClick={toggleCompact}
            >
              compact: {compact ? '开' : '关'}
            </button>
            <button
              type="button"
              className={`siu-mt-preview-btn${narrow ? ' is-active' : ''}`}
              onClick={() => setNarrow((v) => !v)}
            >
              侧栏窄屏: {narrow ? '开' : '关'}
            </button>
          </div>
        </div>

        <div className="siu-mt-preview-event" data-testid="preview-event">
          {eventText}
        </div>

        <div className="siu-mt-preview-stage">
          <div className={`siu-mt-preview-frame${narrow ? ' is-narrow' : ''}`}>
            <MergeTrainView
              projectId="p1"
              compact={compact}
              onOpenThread={(projectId, threadId) =>
                setEventText(
                  `onOpenThread(${projectId}${threadId ? `, ${threadId}` : ''}) 已触发`,
                )
              }
              onClose={() => setEventText('onClose() 已触发')}
            />
          </div>
        </div>
      </div>
    </>
  );
}

const rootEl = document.getElementById('root') ?? document.getElementById('app');
if (rootEl) {
  createRoot(rootEl).render(<PreviewApp />);
}

export default PreviewApp;
