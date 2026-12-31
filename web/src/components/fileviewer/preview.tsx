import * as React from 'react';
import { createRoot } from 'react-dom/client';
import { FileViewerModal } from './FileViewerModal';

interface MockFile {
  content: string;
  truncated?: boolean;
  binary?: boolean;
  totalLines?: number;
}

const TSX_SAMPLE = `// SuperIU WebUI · Chat 面板示例
import * as React from 'react';
import type { ChatMessage } from '../../api/types';

export interface ChatPanelProps {
  messages: ChatMessage[];
  title: string;
  onSend?: (text: string) => Promise<void>;
}

/** 渲染消息列表，并展示代码预览弹窗入口。 */
export function ChatPanel({ messages, title, onSend }: ChatPanelProps) {
  const [draft, setDraft] = React.useState('');
  const [count, setCount] = React.useState<number>(0);

  React.useEffect(() => {
    setCount(messages.length);
  }, [messages]);

  const submit = async () => {
    const text = draft.trim();
    if (!text) return;
    await onSend?.(text);
    setDraft('');
  };

  return (
    <section className="chat-panel" data-count={count}>
      <header className="chat-header">
        <h2>{title}</h2>
        <span className="badge">{count} 条消息</span>
      </header>
      <div className="chat-list">
        {messages.map((msg) => (
          <article key={msg.id} className={\`msg msg-\${msg.role}\`}>
            <strong>{msg.authorLabel ?? msg.role}</strong>
            <p>{msg.parts.map((p) => ('text' in p ? p.text : '')).join('')}</p>
          </article>
        ))}
      </div>
      <footer className="composer">
        <input
          value={draft}
          placeholder="输入消息，回车发送…"
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') void submit();
          }}
        />
        <button type="button" disabled={!draft.trim()} onClick={() => void submit()}>
          发送
        </button>
      </footer>
    </section>
  );
}

export default ChatPanel;
`;

const GO_SAMPLE = `// Package server wires the HTTP bridge for the WebUI.
package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const maxReadBytes = 256 * 1024

// FileContent is returned by POST /api/readFile.
type FileContent struct {
	Content    string \`json:"content"\`
	Truncated  bool   \`json:"truncated"\`
	Binary     bool   \`json:"binary"\`
	TotalLines int    \`json:"totalLines"\`
}

func (s *Server) handleReadFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ProjectID string \`json:"projectId"\`
		Path      string \`json:"path"\`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("bad request: %v", err), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}
	// TODO: resolve against the project root and reject path traversal.
	_ = maxReadBytes
	writeJSON(w, FileContent{Content: "ok", TotalLines: 1})
}
`;

const SHELL_SAMPLE = `#!/usr/bin/env bash
# Deploy SuperIU WebUI preview to the staging host.
set -euo pipefail

APP_NAME="superiu-webui"
REMOTE="dev@staging.example.com"
TARGET="/srv/\${APP_NAME}"

echo "==> Building \${APP_NAME} ..."
npx esbuild web/src/components/fileviewer/preview.tsx \\
  --bundle --outfile=web/fileviewer-preview.js --loader:.css=css

if [[ "\${1:-}" == "--dry-run" ]]; then
  echo "Dry run complete: \${TARGET}"
  exit 0
fi

rsync -az --delete web/ "\${REMOTE}:\${TARGET}/"
echo "Deployed to \${REMOTE}:\${TARGET}"
`;

const YAML_SAMPLE = `# SuperIU preview configuration
project:
  name: superiu
  theme: dark
  maxFileBytes: 262144
  features:
    - fileViewer
    - terminalDrawer
  server:
    host: 127.0.0.1
    port: 8787
    readFile: true
    writeFile: false
`;

const JSON_SAMPLE = `{
  "name": "superiu-webui",
  "version": "0.2.0",
  "private": true,
  "features": {
    "fileViewer": true,
    "terminalDrawer": true,
    "maxLines": 12000
  },
  "paths": [
    "src/components/fileviewer/FileViewerModal.tsx",
    "src/components/fileviewer/codeHighlight.ts"
  ]
}
`;

const BIG_SAMPLE = `package big

// Simulated large file: only the first 256KB is returned by the backend.
` + Array.from({ length: 40 }, (_, i) => `func generatedLine${i + 1}() string { return "line ${i + 1}" }`).join('\n') + '\n';

const MOCK_FILES: Record<string, MockFile> = {
  'src/components/chat/App.tsx': { content: TSX_SAMPLE },
  'internal/server/server.go': { content: GO_SAMPLE },
  'scripts/deploy.sh': { content: SHELL_SAMPLE },
  'config.yaml': { content: YAML_SAMPLE },
  'package.json': { content: JSON_SAMPLE },
  'internal/big.go': {
    content: BIG_SAMPLE,
    truncated: true,
    totalLines: 2400,
  },
  'assets/logo.png': {
    content: '',
    binary: true,
  },
};

const FILE_LIST = [
  'src/components/chat/App.tsx',
  'internal/server/server.go',
  'scripts/deploy.sh',
  'config.yaml',
  'package.json',
  'internal/big.go',
  'assets/logo.png',
];

// Install the mock bridge before React mounts so the modal's first readFile
// request is intercepted (child effects run before parent effects).
function installPreviewMockFetch() {
  const originalFetch = window.fetch.bind(window);
  const mockFetch: typeof fetch = async (input, init) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const method = init?.method ? String(init.method).toUpperCase() : 'GET';
    if (method === 'POST' && url.startsWith('/api/')) {
      const apiName = url.slice('/api/'.length);
      let body: Record<string, unknown> = {};
      try {
        body = JSON.parse(String(init?.body ?? '{}')) as Record<string, unknown>;
      } catch {
        body = {};
      }
      if (apiName === 'readFile') {
        await new Promise((r) => window.setTimeout(r, 40));
        const path = String(body.path ?? '');
        const file = MOCK_FILES[path];
        if (!file) {
          return new Response(JSON.stringify({ ok: false, error: `文件不存在：${path}` }), {
            status: 404,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        const payload = {
          content: file.content,
          truncated: !!file.truncated,
          binary: !!file.binary,
          totalLines: file.totalLines ?? file.content.split('\n').length,
        };
        return new Response(JSON.stringify(payload), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (apiName === 'writeFile') {
        const path = String(body.path ?? '');
        const content = String(body.content ?? '');
        const file = MOCK_FILES[path];
        if (file) {
          file.content = content;
          file.totalLines = content.split('\n').length;
        }
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    return originalFetch(input as RequestInfo, init);
  };
  window.fetch = mockFetch;
}

function PreviewApp() {
  const initialTheme = React.useMemo<'light' | 'dark'>(() => {
    if (typeof window === 'undefined') return 'dark';
    const p = new URLSearchParams(window.location.search).get('theme');
    return p === 'light' ? 'light' : 'dark';
  }, []);
  const initialPath = React.useMemo(() => {
    if (typeof window === 'undefined') return FILE_LIST[0];
    const p = new URLSearchParams(window.location.search).get('file');
    return p && MOCK_FILES[p] ? p : FILE_LIST[0];
  }, []);
  const [theme, setTheme] = React.useState<'light' | 'dark'>(initialTheme);
  const [filePath, setFilePath] = React.useState<string | null>(initialPath);
  const [open, setOpen] = React.useState(true);
  const [readOnly, setReadOnly] = React.useState(false);

  React.useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  const selectFile = (path: string) => {
    setFilePath(path);
    setOpen(true);
    try {
      const url = new URL(window.location.href);
      url.searchParams.set('file', path);
      window.history.replaceState(null, '', url.toString());
    } catch {
      // ignore in sandboxed preview contexts
    }
  };

  const toggleTheme = () => {
    const next = theme === 'dark' ? 'light' : 'dark';
    setTheme(next);
    try {
      const url = new URL(window.location.href);
      url.searchParams.set('theme', next);
      window.history.replaceState(null, '', url.toString());
    } catch {
      // ignore
    }
  };

  return (
    <div className="fv-preview-page">
      <h1>FileViewerModal 预览</h1>
      <p>
        点击下方文件模拟 Context 面板路径入口：读取 mock 的 /api/readFile，支持只读/编辑切换、
        Ctrl+S / Cmd+S 保存、未保存确认、复制、下载、换行切换与亮暗主题。
      </p>
      <div className="fv-preview-bar">
        <button type="button" onClick={toggleTheme}>
          切换到{theme === 'dark' ? '浅色' : '深色'}主题
        </button>
        <button type="button" onClick={() => setOpen((v) => !v)}>
          {open ? '关闭弹窗' : '打开弹窗'}
        </button>
        <button
          type="button"
          className={readOnly ? 'is-active' : undefined}
          onClick={() => setReadOnly((v) => !v)}
        >
          {readOnly ? '只读模式：开' : '只读模式：关'}
        </button>
      </div>
      <div className="fv-preview-files">
        {FILE_LIST.map((path) => (
          <button
            key={path}
            type="button"
            className={filePath === path ? 'is-active' : undefined}
            onClick={() => selectFile(path)}
          >
            {path}
          </button>
        ))}
      </div>
      <FileViewerModal
        open={open}
        onClose={() => setOpen(false)}
        projectId="superiu"
        filePath={filePath}
        readOnly={readOnly}
      />
    </div>
  );
}

const rootEl = document.getElementById('root');
if (rootEl) {
  installPreviewMockFetch();
  createRoot(rootEl).render(<PreviewApp />);
}
