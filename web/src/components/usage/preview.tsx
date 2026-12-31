import React, { useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type { ApiBridge } from '../../api/types';
import { UsageBadge, type UsageSessionStats, type UsageStats } from './UsageBadge';
import './usage.css';

const SESSIONS: UsageSessionStats[] = [
  {
    threadId: 't1',
    title: 'WebUI 骨架与数据桥',
    agent: 'claude',
    model: 'claude-opus-4-6',
    totalTokens: 558000,
    inputTokens: 120000,
    outputTokens: 18000,
    cacheReadTokens: 420000,
    cacheWriteTokens: 0,
    costUSD: 4.21,
    contextWindow: 200000,
    lastContextTokens: 78000,
  },
  {
    threadId: 't2',
    title: 'Mygo 窗口集成',
    agent: 'codex',
    model: 'gpt-5.3-codex',
    totalTokens: 252000,
    inputTokens: 80000,
    outputTokens: 12000,
    cacheReadTokens: 160000,
    cacheWriteTokens: 0,
    costUSD: 1.44,
    contextWindow: 400000,
    lastContextTokens: 62000,
  },
  {
    threadId: 't3',
    title: 'RPC 桥接',
    agent: 'agy',
    model: 'gemini-3-pro',
    totalTokens: 264000,
    inputTokens: 45000,
    outputTokens: 9000,
    cacheReadTokens: 210000,
    cacheWriteTokens: 0,
    costUSD: 1.05,
    contextWindow: 1000000,
    lastContextTokens: 52000,
  },
  {
    threadId: 't4',
    title: 'Mock 数据与交互',
    agent: 'pi',
    model: 'pi-4',
    totalTokens: 127000,
    inputTokens: 30000,
    outputTokens: 7000,
    cacheReadTokens: 90000,
    cacheWriteTokens: 0,
    costUSD: 0.32,
    contextWindow: 200000,
    lastContextTokens: 31000,
  },
];

function aggregateStats(sessions: UsageSessionStats[]): UsageStats {
  const out: UsageStats = {
    ok: true,
    totalTokens: 0,
    inputTokens: 0,
    outputTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    costUSD: 0,
    contextWindow: 200000,
    lastContextTokens: 0,
    sessions,
    updatedAt: new Date().toISOString(),
  };
  for (const s of sessions) {
    out.totalTokens += s.totalTokens;
    out.inputTokens += s.inputTokens;
    out.outputTokens += s.outputTokens;
    out.cacheReadTokens += s.cacheReadTokens;
    out.cacheWriteTokens = (out.cacheWriteTokens || 0) + (s.cacheWriteTokens || 0);
    out.costUSD += s.costUSD;
    if ((s.lastContextTokens || 0) > out.lastContextTokens) {
      out.lastContextTokens = s.lastContextTokens || 0;
      out.contextWindow = s.contextWindow || 200000;
    }
  }
  out.costUSD = Math.round(out.costUSD * 1e6) / 1e6;
  return out;
}

const mockBridge = {
  getUsageStats: async (params: { projectId: string; threadId?: string }): Promise<UsageStats> => {
    if (params.threadId) {
      const found = SESSIONS.find((s) => s.threadId === params.threadId);
      if (found) return aggregateStats([found]);
    }
    return aggregateStats(SESSIONS.slice(0, 3));
  },
} as unknown as ApiBridge;

function PreviewApp() {
  const initialThread = useMemo(() => {
    if (typeof window === 'undefined') return '';
    return new URLSearchParams(window.location.search).get('thread') || '';
  }, []);
  const initialTheme = useMemo(() => {
    if (typeof window === 'undefined') return 'light';
    return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
  }, []);
  const [threadId, setThreadId] = useState(initialThread);
  const [theme, setTheme] = useState<'light' | 'dark'>(initialTheme);

  return (
    <div className="siu-usage-preview" data-theme={theme}>
      <div className="siu-usage-preview-inner">
        <h1>会话 Token 用量徽标与统计面板</h1>
        <p className="siu-usage-preview-desc">
          顶栏徽章显示当前上下文占用（⬡ 已用 / 窗口）与细环形进度条，点击展开统计面板：上下文进度、
          输入/输出/缓存 token 明细、费用与项目内会话消耗排行。数据来自 <code>/api/getUsageStats</code>，
          每 15 秒在页面可见时刷新。
        </p>

        <div className="siu-usage-preview-bar">
          <button
            type="button"
            className={!threadId ? 'is-active' : undefined}
            onClick={() => setThreadId('')}
          >
            项目聚合 (threadId 为空)
          </button>
          {SESSIONS.map((s) => (
            <button
              type="button"
              key={s.threadId}
              className={threadId === s.threadId ? 'is-active' : undefined}
              onClick={() => setThreadId(s.threadId)}
            >
              {s.threadId} · {s.title}
            </button>
          ))}
          <button type="button" onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}>
            {theme === 'dark' ? '切换浅色' : '切换深色'}
          </button>
        </div>

        <div className="siu-usage-preview-topbar">
          <div className="siu-usage-preview-topbar-left">
            <span className="siu-usage-preview-topbar-title">
              {threadId ? `会话 ${threadId}` : 'SuperIU 项目 · 主对话头部'}
            </span>
            <span className="siu-usage-preview-topbar-sub">
              顶栏右侧徽章（compact=false）
            </span>
          </div>
          <div className="siu-usage-preview-topbar-right">
            <UsageBadge projectId="p1" threadId={threadId || undefined} bridge={mockBridge} />
          </div>
        </div>

        <div className="siu-usage-preview-card">
          <div className="siu-usage-preview-card-title">挂载点示例：进度卡上方（compact 徽章）</div>
          <div className="siu-usage-preview-mount">
            <span>进度卡上方挂载区</span>
            <UsageBadge projectId="p1" threadId={threadId || undefined} bridge={mockBridge} compact />
          </div>
        </div>
      </div>
    </div>
  );
}

const rootEl = document.getElementById('root');
if (rootEl) {
  createRoot(rootEl).render(<PreviewApp />);
}
