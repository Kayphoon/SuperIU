import React, { useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type { ApiBridge, FeatureProgressData, FeatureProgressItem } from '../../api/types';
import { FeatureProgressBadge } from './FeatureProgressBadge';
import './featureprogress.css';

const TITLES = [
  'WebUI 骨架与数据桥',
  'Mygo 窗口集成',
  'RPC 桥接',
  'Mock 数据与交互',
  'SSE 事件中心',
  '全局搜索',
  '文件树浏览',
  '任务产出审查',
  '终端画面',
  '设置面板',
  '命令面板',
  '快捷键系统',
  '桌面通知',
  'Token 用量徽标',
  '进度卡片跳转',
  '收件箱快捷回复',
  '主对话流式渲染',
  '消息合并与去重',
  '上下文文件 Pin',
  '记忆编辑撤销',
  '多项目切换',
  '需求看板',
];

const MASTER_SHA = '9f3c2a7b1d4e5f60718293a4b5c6d7e8f9012345';

function makeItems(): FeatureProgressItem[] {
  return TITLES.map((title, i) => {
    const status: FeatureProgressItem['status'] =
      i < 13 ? 'merged' : i < 18 ? 'doneUnmerged' : 'working';
    const sha = (0x1000 + i).toString(16).padStart(40, '0');
    return {
      id: `fp-${String(i + 1).padStart(2, '0')}`,
      title,
      status,
      branch: `feat/feature-${String(i + 1).padStart(2, '0')}`,
      sha,
      mergedSha: status === 'merged' ? MASTER_SHA : '',
    };
  });
}

function buildData(items: FeatureProgressItem[]): FeatureProgressData {
  const counts = { total: items.length, working: 0, doneUnmerged: 0, merged: 0 };
  for (const it of items) counts[it.status] += 1;
  return {
    ok: true,
    updatedAt: new Date().toISOString(),
    masterSha: MASTER_SHA,
    counts,
    features: items,
  };
}

function makeMockBridge(initial: FeatureProgressItem[]): ApiBridge {
  let items = initial;
  const bridge = {
    getFeatureProgress: async (): Promise<FeatureProgressData> => buildData(items),
    // Preview-only helper wired to the toggle button below.
    advance: () => {
      const next = items.map((it) => ({ ...it }));
      const idx = next.findIndex((it) => it.status === 'doneUnmerged');
      if (idx >= 0) {
        next[idx].status = 'merged';
        next[idx].mergedSha = MASTER_SHA;
        items = next;
      }
      return buildData(items);
    },
  };
  return bridge as unknown as ApiBridge & { advance: () => FeatureProgressData };
}

function PreviewApp() {
  const initialTheme = useMemo(() => {
    if (typeof window === 'undefined') return 'light';
    return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
  }, []);
  const [theme, setTheme] = useState<'light' | 'dark'>(initialTheme);
  const [version, setVersion] = useState(0);
  const items = useMemo(() => makeItems(), []);
  const bridge = useMemo(() => makeMockBridge(items), [items]);

  const advance = () => {
    (bridge as unknown as { advance: () => FeatureProgressData }).advance();
    setVersion((v) => v + 1);
  };

  return (
    <div className="siu-fp-preview" data-theme={theme}>
      <div className="siu-fp-preview-inner">
        <h1>功能进度状态条与展开面板</h1>
        <p className="siu-fp-preview-desc">
          顶栏状态条以无边框纯文字显示「已进 master · 待合并 · 开发中」，点击展开分组列表。
          数据来自 <code>/api/getFeatureProgress</code>，页面可见时每 5 秒刷新。
        </p>

        <div className="siu-fp-preview-bar">
          <button type="button" onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}>
            {theme === 'dark' ? '切换浅色' : '切换深色'}
          </button>
          <button type="button" onClick={advance} data-version={version}>
            模拟合并一个功能
          </button>
        </div>

        <div className="siu-fp-preview-topbar">
          <span className="siu-fp-preview-topbar-title">SuperIU 顶栏预览</span>
          <div className="siu-fp-preview-topbar-actions">
            <FeatureProgressBadge key={version} projectId="p1" bridge={bridge} />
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
