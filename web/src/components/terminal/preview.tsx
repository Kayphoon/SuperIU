import * as React from 'react';
import { createRoot } from 'react-dom/client';
import { TerminalDrawer } from './TerminalDrawer';

/* ------------------------------------------------------------------ */
/* Mock TUI screen with ANSI colors, box drawing and Chinese/English    */
/* ------------------------------------------------------------------ */

const INITIAL_SCREEN = [
  '\x1b[2J\x1b[H\x1b[?25l',
  '\x1b[1m╭──────────────────────────────────────────────────────────────────────╮\x1b[0m',
  '\x1b[1m│\x1b[0m \x1b[96mClaude Code\x1b[0m · \x1b[1mSuperIU WebUI 终端画面预览\x1b[0m                         \x1b[1m│\x1b[0m',
  '\x1b[1m│\x1b[0m 项目 \x1b[33msuperiu\x1b[0m · 子线程 \x1b[35m#18 webui-terminal\x1b[0m · 状态 \x1b[32mworking\x1b[0m          \x1b[1m│\x1b[0m',
  '\x1b[1m╰──────────────────────────────────────────────────────────────────────╯\x1b[0m',
  '',
  '\x1b[90m●\x1b[0m 正在读取 web/src/components/terminal/TerminalDrawer.tsx',
  '\x1b[90m●\x1b[0m 正在运行测试 \x1b[36mnpx esbuild ...\x1b[0m',
  '',
  '\x1b[1m╭─ 权限确认 ───────────────────────────────────────────────────────────╮\x1b[0m',
  '\x1b[1m│\x1b[0m 需要执行以下命令，是否允许？                                         \x1b[1m│\x1b[0m',
  '\x1b[1m│\x1b[0m \x1b[93m$\x1b[0m npm run test:ansi -- --watch=false                                  \x1b[1m│\x1b[0m',
  '\x1b[1m│\x1b[0m                                                                      \x1b[1m│\x1b[0m',
  '\x1b[44m\x1b[97m│  ❯ 1. 允许 (Allow once)                                             │\x1b[0m',
  '\x1b[1m│\x1b[0m    2. 总是允许 (Always allow)                                        \x1b[1m│\x1b[0m',
  '\x1b[1m│\x1b[0m \x1b[31m  3. 拒绝 (Deny)\x1b[0m                                                   \x1b[1m│\x1b[0m',
  '\x1b[1m╰──────────────────────────────────────────────────────────────────────╯\x1b[0m',
  '',
  '\x1b[90m↑/↓ 选择 · Enter 确认 · Esc 取消 · Ctrl+C 中断\x1b[0m',
  '\x1b[2A\x1b[1G\x1b[?25l',
  '',
  '\x1b[32m✓\x1b[0m 已加载 \x1b[1m6\x1b[0m 个文件，\x1b[31m0\x1b[0m 个错误',
  '\x1b[90m等待子线程输出…\x1b[0m',
].join('\n');

function nowStamp(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function PreviewApp() {
  const initialPlacement = React.useMemo<'bottom' | 'right'>(() => {
    if (typeof window === 'undefined') return 'bottom';
    const p = new URLSearchParams(window.location.search).get('placement');
    return p === 'right' ? 'right' : 'bottom';
  }, []);
  const [placement, setPlacement] = React.useState<'bottom' | 'right'>(initialPlacement);
  const [open, setOpen] = React.useState(true);
  const screenRef = React.useRef(INITIAL_SCREEN);
  const tickRef = React.useRef(0);

  const loadScreen = React.useCallback(
    async (_projectId: string, _threadId?: string) => screenRef.current,
    [],
  );

  // Simulate live terminal output: append one line every second.
  React.useEffect(() => {
    const samples = [
      '\x1b[36m●\x1b[0m 读取 \x1b[1mweb/src/components/terminal/terminal.css\x1b[0m',
      '\x1b[36m●\x1b[0m 执行 \x1b[33mnpx tsc --noEmit\x1b[0m',
      '\x1b[32m✓\x1b[0m 类型检查通过 \x1b[90m(0 errors)\x1b[0m',
      '\x1b[35m◆\x1b[0m 正在解析 ANSI SGR 序列 \x1b[90m[30-37 / 90-97 / 40-47 / 1]\x1b[0m',
      '\x1b[33m!\x1b[0m 已清理控制序列 \x1b[2J \x1b[H \x1b[?25l',
      '\x1b[32m✓\x1b[0m 中文与边框字符 ╭╮╰╯│─ 显示正常',
    ];
    const timer = window.setInterval(() => {
      tickRef.current += 1;
      const n = tickRef.current;
      const line = samples[(n - 1) % samples.length];
      screenRef.current += `\n\x1b[90m[${nowStamp()}]\x1b[0m ${line} \x1b[90m#${n}\x1b[0m`;
      if (screenRef.current.length > 24000) {
        const cut = screenRef.current.length - 18000;
        const nl = screenRef.current.indexOf('\n', cut);
        screenRef.current = nl >= 0 ? screenRef.current.slice(nl + 1) : screenRef.current;
      }
    }, 1000);
    return () => window.clearInterval(timer);
  }, []);

  // Mock the HTTP bridge for sendInput / sendKey so the preview stays interactive.
  React.useEffect(() => {
    const originalFetch = window.fetch.bind(window);
    const mockFetch: typeof fetch = async (input, init) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const method = init?.method ? String(init.method).toUpperCase() : 'GET';
      if (method === 'POST' && url.startsWith('/api/')) {
        const apiName = url.slice('/api/'.length);
        if (apiName === 'sendInput' || apiName === 'sendKey') {
          let text = '';
          let key = '';
          try {
            const body = JSON.parse(String(init?.body ?? '{}')) as {
              text?: string;
              key?: string;
            };
            text = body.text ?? '';
            key = body.key ?? '';
          } catch {
            // ignore malformed preview body
          }
          if (apiName === 'sendInput') {
            screenRef.current += `\n\x1b[36m›\x1b[0m ${text}`;
          } else {
            screenRef.current += `\n\x1b[90m[${nowStamp()}]\x1b[0m \x1b[35mkey\x1b[0m ${key}`;
          }
          return new Response(JSON.stringify({ ok: true }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
      }
      return originalFetch(input as RequestInfo, init);
    };
    window.fetch = mockFetch;
    return () => {
      window.fetch = originalFetch;
    };
  }, []);

  const changePlacement = (next: 'bottom' | 'right') => {
    setPlacement(next);
    setOpen(true);
    try {
      const url = new URL(window.location.href);
      url.searchParams.set('placement', next);
      window.history.replaceState(null, '', url.toString());
    } catch {
      // history may be unavailable in sandboxed preview contexts
    }
  };

  return (
    <div className="term-preview-page">
      <h1>TerminalDrawer 预览</h1>
      <p>
        模拟子线程的实时 TUI 画面：每 1 秒追加模拟输出，每 1.5 秒由组件自动跟随刷新。
        支持工具栏开关、手动刷新、回到底部、复制全部、字号切换、拖拽把手（底部模式）以及
        底部按键与输入框。
      </p>
      <div className="term-preview-bar">
        <button
          type="button"
          className={placement === 'bottom' ? 'is-active' : undefined}
          onClick={() => changePlacement('bottom')}
        >
          底部抽屉 (placement=bottom)
        </button>
        <button
          type="button"
          className={placement === 'right' ? 'is-active' : undefined}
          onClick={() => changePlacement('right')}
        >
          右侧抽屉 (placement=right)
        </button>
        <button type="button" onClick={() => setOpen((v) => !v)}>
          {open ? '关闭抽屉' : '打开抽屉'}
        </button>
      </div>
      <TerminalDrawer
        open={open}
        onClose={() => setOpen(false)}
        projectId="superiu"
        threadId="thread-18"
        title="Claude Code · 子线程 #18"
        agent="claude"
        placement={placement}
        height={placement === 'bottom' ? 360 : undefined}
        loadScreen={loadScreen}
      />
    </div>
  );
}

const rootEl = document.getElementById('root');
if (rootEl) {
  createRoot(rootEl).render(<PreviewApp />);
}
