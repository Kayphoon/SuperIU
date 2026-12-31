import * as React from 'react';

export interface EmptyStateProps {
  projectName?: string;
  onPick?: (text: string) => void;
}

interface Suggestion {
  title: string;
  detail: string;
  prompt: string;
  icon: React.ReactNode;
}

const SUGGESTIONS: Suggestion[] = [
  {
    title: '梳理当前项目状态',
    detail: '看看进行中的任务、未读汇报和阻塞项',
    prompt: '帮我梳理当前项目的状态：进行中的任务、待处理的汇报，以及需要注意的阻塞项。',
    icon: (
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
        <path d="M4 6h16M4 12h16M4 18h10" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
      </svg>
    ),
  },
  {
    title: '拆解一个新功能',
    detail: '从需求到任务清单，分派给子线程并行推进',
    prompt: '我想做一个新功能，请先帮我把需求拆解成清晰的任务清单，并规划如何分派给子线程并行推进。',
    icon: (
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
        <rect x="4" y="4" width="6.5" height="6.5" rx="1.8" stroke="currentColor" strokeWidth="1.7" />
        <rect x="13.5" y="4" width="6.5" height="6.5" rx="1.8" stroke="currentColor" strokeWidth="1.7" />
        <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.8" stroke="currentColor" strokeWidth="1.7" />
        <path d="M16.75 13.5v6.5M13.5 16.75H20" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
      </svg>
    ),
  },
  {
    title: '审查最近的改动',
    detail: '查看 diff，找出风险点并给出修复建议',
    prompt: '请审查最近的代码改动（diff），重点关注潜在 bug、边界条件和回归风险，并给出具体的修复建议。',
    icon: (
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
        <path d="M8 6l-4 6 4 6M16 6l4 6-4 6M13.5 4l-3 16" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    ),
  },
  {
    title: '写一份测试计划',
    detail: '覆盖关键路径、边界条件与回归风险',
    prompt: '请为当前项目写一份测试计划，覆盖关键路径、边界条件和回归风险，并列出优先验证的用例。',
    icon: (
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
        <path d="M9 4h6M9 4a2 2 0 00-2 2v1H5.5v13h13V7H17V6a2 2 0 00-2-2M9 4v3h6V4M8.5 13l2.2 2.2 4.3-4.6" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    ),
  },
];

export function EmptyState({ projectName, onPick }: EmptyStateProps) {
  return (
    <div className="siu-empty">
      <div className="siu-empty-inner">
        <div className="siu-empty-logo" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none">
            <path
              d="M12 3.2l2.2 6.6 6.6 2.2-6.6 2.2L12 20.8l-2.2-6.6L3.2 12l6.6-2.2L12 3.2z"
              fill="currentColor"
              fillOpacity="0.9"
            />
          </svg>
        </div>
        <h1 className="siu-empty-title">今天想推进什么？</h1>
        <p className="siu-empty-subtitle">
          {projectName ? `在 ${projectName} 里描述目标，SuperIU 会拆解并分派给子线程。` : '描述你的目标，SuperIU 会拆解并分派给子线程。'}
        </p>

        <div className="siu-empty-grid">
          {SUGGESTIONS.map((s, i) => (
            <button
              key={i}
              type="button"
              className="siu-empty-card"
              onClick={() => onPick?.(s.prompt)}
            >
              <span className="siu-empty-card-icon" aria-hidden="true">
                {s.icon}
              </span>
              <span className="siu-empty-card-body">
                <span className="siu-empty-card-title">{s.title}</span>
                <span className="siu-empty-card-detail">{s.detail}</span>
              </span>
              <svg className="siu-empty-card-arrow" viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
                <path d="M7 17L17 7M9 7h8v8" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

export default EmptyState;
