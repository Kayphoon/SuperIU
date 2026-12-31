import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type ReactNode,
} from 'react';
import type {
  ApiBridge,
  BootstrapData,
  ContextData,
  MemoryNote,
  ModelOption,
} from '../../api/types';
import {
  DEFAULT_SETTINGS,
  useSettings,
  type WebUISettings,
} from './settingsStore';
// @ts-ignore -- CSS is handled by the bundler (esbuild/Vite) and linked in preview HTML.
import './settings.css';

export type SettingsSection = 'general' | 'appearance' | 'engine' | 'context' | 'connection';

export interface SettingsModalProps {
  open: boolean;
  onClose: () => void;
  bridge?: ApiBridge;
  initialSection?: SettingsSection;
  onOpenContext?: (projectId: string) => void;
}

type SettingsPatch = (patch: Partial<WebUISettings>) => void;

interface SectionMeta {
  id: SettingsSection;
  label: string;
  en: string;
  title: string;
  description: string;
}

const SECTIONS: SectionMeta[] = [
  {
    id: 'general',
    label: '通用',
    en: 'General',
    title: '通用',
    description: '对话进度、通知与界面字号偏好。',
  },
  {
    id: 'appearance',
    label: '外观',
    en: 'Appearance',
    title: '外观',
    description: '主题模式与实时效果预览。',
  },
  {
    id: 'engine',
    label: '主对话与模型',
    en: 'Engine',
    title: '主对话与模型',
    description: '默认主线程 Agent、模型与执行守卫。',
  },
  {
    id: 'context',
    label: '记忆与 Context',
    en: '',
    title: '记忆与 Context',
    description: '项目记忆概览与自动整理偏好。',
  },
  {
    id: 'connection',
    label: '连接',
    en: 'Connection',
    title: '连接',
    description: 'RPC 连接状态、服务端地址与本地设置。',
  },
];

const AGENTS = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'agy', label: 'AGY' },
  { id: 'pi', label: 'Pi' },
] as const;

const THEME_OPTIONS: Array<{ id: WebUISettings['theme']; label: string; hint: string }> = [
  { id: 'light', label: '浅色', hint: '明亮清爽' },
  { id: 'dark', label: '深色', hint: '低光护眼' },
  { id: 'system', label: '跟随系统', hint: '自动切换' },
];

function nowMs(): number {
  if (typeof performance !== 'undefined' && typeof performance.now === 'function') {
    return performance.now();
  }
  return Date.now();
}

function Icon({
  name,
  size = 16,
}: {
  name: SettingsSection | 'close' | 'check';
  size?: number;
}) {
  const base = {
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.8,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
    'aria-hidden': true,
  };
  switch (name) {
    case 'general':
      return (
        <svg {...base}>
          <path d="M4 7h9" />
          <circle cx="16.5" cy="7" r="2.5" />
          <path d="M4 17h3" />
          <circle cx="10.5" cy="17" r="2.5" />
          <path d="M16 17h4" />
        </svg>
      );
    case 'appearance':
      return (
        <svg {...base}>
          <circle cx="12" cy="12" r="8.5" />
          <path d="M12 3.5a8.5 8.5 0 0 1 0 17z" fill="currentColor" stroke="none" />
        </svg>
      );
    case 'engine':
      return (
        <svg {...base}>
          <path d="M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3z" />
          <path d="M18.5 15l.8 1.9 1.9.8-1.9.8-.8 1.9-.8-1.9-1.9-.8 1.9-.8.8-1.9z" />
        </svg>
      );
    case 'context':
      return (
        <svg {...base}>
          <ellipse cx="12" cy="6" rx="7" ry="3" />
          <path d="M5 6v6c0 1.7 3.1 3 7 3s7-1.3 7-3V6" />
          <path d="M5 12v6c0 1.7 3.1 3 7 3s7-1.3 7-3v-6" />
        </svg>
      );
    case 'connection':
      return (
        <svg {...base}>
          <path d="M9 7V4" />
          <path d="M15 7V4" />
          <path d="M7 7h10v4a5 5 0 0 1-10 0V7z" />
          <path d="M12 16v4" />
        </svg>
      );
    case 'close':
      return (
        <svg {...base}>
          <path d="M6 6l12 12" />
          <path d="M18 6L6 18" />
        </svg>
      );
    case 'check':
      return (
        <svg {...base}>
          <path d="M5 12.5l4.2 4.2L19 7" />
        </svg>
      );
    default:
      return null;
  }
}

function Switch({
  checked,
  onChange,
  label,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className={`siu-switch${checked ? ' is-on' : ''}`}
      onClick={() => onChange(!checked)}
    >
      <span className="siu-switch-thumb" />
    </button>
  );
}

function SettingsGroup({
  title,
  description,
  children,
}: {
  title?: string;
  description?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="siu-settings-group">
      {title || description ? (
        <div className="siu-group-head">
          {title ? <h3>{title}</h3> : null}
          {description ? <p>{description}</p> : null}
        </div>
      ) : null}
      <div className="siu-group-card">{children}</div>
    </section>
  );
}

function SettingRow({
  title,
  description,
  children,
}: {
  title: string;
  description?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="siu-setting-row">
      <div className="siu-setting-copy">
        <div className="siu-setting-title">{title}</div>
        {description ? <div className="siu-setting-desc">{description}</div> : null}
      </div>
      <div className="siu-setting-control">{children}</div>
    </div>
  );
}

function Segmented<T extends string>({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: T;
  options: Array<{ value: T; label: string; hint?: string }>;
  onChange: (value: T) => void;
  ariaLabel: string;
}) {
  return (
    <div className="siu-segmented" role="radiogroup" aria-label={ariaLabel}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="radio"
          aria-checked={value === option.value}
          className={`siu-segmented-item${value === option.value ? ' is-active' : ''}`}
          onClick={() => onChange(option.value)}
        >
          <span className="siu-segmented-label">{option.label}</span>
          {option.hint ? <span className="siu-segmented-hint">{option.hint}</span> : null}
        </button>
      ))}
    </div>
  );
}

function ThemeSwatch({ theme }: { theme: WebUISettings['theme'] }) {
  const pane = (kind: 'light' | 'dark', key?: string) => (
    <div key={key} className={`siu-swatch-pane is-${kind}`}>
      <span className="siu-swatch-line is-strong" />
      <span className="siu-swatch-line" />
      <span className="siu-swatch-line is-short" />
      <span className="siu-swatch-btn" />
    </div>
  );

  if (theme === 'system') {
    return (
      <div className="siu-theme-swatch is-system" aria-hidden="true">
        {pane('light', 'light')}
        {pane('dark', 'dark')}
      </div>
    );
  }
  return (
    <div className={`siu-theme-swatch is-${theme}`} aria-hidden="true">
      {pane(theme)}
    </div>
  );
}

function LivePreview({
  theme,
  fontSize,
}: {
  theme: WebUISettings['theme'];
  fontSize: WebUISettings['fontSize'];
}) {
  const themeLabel = theme === 'light' ? '浅色' : theme === 'dark' ? '深色' : '跟随系统';
  const fontLabel =
    fontSize === 'compact' ? '紧凑 12px' : fontSize === 'large' ? '宽松 14px' : '标准 13px';
  return (
    <div className="siu-live-preview" aria-label="主题实时预览">
      <div className="siu-live-preview-head">
        <div className="siu-live-avatar" aria-hidden="true">
          S
        </div>
        <div className="siu-live-preview-copy">
          <div className="siu-live-title">SuperIU 主题预览</div>
          <div className="siu-live-subtitle">
            当前主题：{themeLabel} · 字号：{fontLabel}
          </div>
        </div>
        <span className="siu-live-badge">实时</span>
      </div>
      <p className="siu-live-text">
        这是一段示例文字，用于预览当前主题下的正文、边框、输入框与按钮效果。
      </p>
      <div className="siu-live-input">输入消息或指令…</div>
      <div className="siu-live-actions">
        <button
          type="button"
          className="siu-button siu-button-primary"
          tabIndex={-1}
          aria-hidden="true"
        >
          主按钮
        </button>
        <button type="button" className="siu-button" tabIndex={-1} aria-hidden="true">
          次按钮
        </button>
        <span className="siu-live-tag">Badge</span>
      </div>
    </div>
  );
}

function GeneralSection({
  settings,
  update,
}: {
  settings: WebUISettings;
  update: SettingsPatch;
}) {
  const [notifyHint, setNotifyHint] = useState<string | null>(null);
  const supported = typeof window !== 'undefined' && typeof Notification !== 'undefined';
  const permission = supported ? Notification.permission : null;

  const handleNotifyChange = (checked: boolean) => {
    update({ notifyOnInbox: checked });
    if (!checked) {
      setNotifyHint(null);
      return;
    }
    if (!supported) {
      setNotifyHint('当前浏览器不支持桌面通知，偏好已保存。');
      return;
    }
    if (Notification.permission === 'denied') {
      setNotifyHint('浏览器已拒绝桌面通知权限，请在浏览器站点设置中允许通知。');
      return;
    }
    if (Notification.permission === 'granted') {
      setNotifyHint(null);
      return;
    }
    setNotifyHint(null);
    try {
      const request = Notification.requestPermission();
      if (request && typeof request.then === 'function') {
        request
          .then((result) => {
            if (result === 'denied') {
              setNotifyHint('桌面通知权限被拒绝，请在浏览器设置中允许通知。');
            } else if (result === 'default') {
              setNotifyHint('尚未授予桌面通知权限。');
            } else {
              setNotifyHint(null);
            }
          })
          .catch(() => setNotifyHint('请求桌面通知权限失败。'));
      }
    } catch {
      setNotifyHint('请求桌面通知权限失败。');
    }
  };

  const hint =
    notifyHint ??
    (settings.notifyOnInbox && supported && permission === 'denied'
      ? '浏览器已拒绝桌面通知权限，请在浏览器站点设置中允许通知。'
      : null);

  return (
    <>
      <SettingsGroup title="对话与进度">
        <SettingRow
          title="首次进入自动展开折叠进度卡"
          description="打开项目时自动展开处于折叠状态的进度卡，方便直接看到子线程进展。"
        >
          <Switch
            checked={settings.autoOpenProgressCards}
            onChange={(next) => update({ autoOpenProgressCards: next })}
            label="首次进入自动展开折叠进度卡"
          />
        </SettingRow>
        <SettingRow
          title="折叠已完成的子线程"
          description="子线程完成后默认折叠其进度与输出，保持主对话区域清爽。"
        >
          <Switch
            checked={settings.collapseCompletedThreads}
            onChange={(next) => update({ collapseCompletedThreads: next })}
            label="折叠已完成的子线程"
          />
        </SettingRow>
        <SettingRow
          title="显示 token 用量与上下文占比"
          description="在消息与线程信息中展示 token 消耗、成本与上下文占比。"
        >
          <Switch
            checked={settings.showTokenUsage}
            onChange={(next) => update({ showTokenUsage: next })}
            label="显示 token 用量与上下文占比"
          />
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup title="通知">
        <SettingRow
          title="Inbox 待拍板桌面通知"
          description="当 Inbox 出现需要你拍板的事项时，尝试通过浏览器桌面通知提醒。"
        >
          <Switch
            checked={settings.notifyOnInbox}
            onChange={handleNotifyChange}
            label="Inbox 待拍板桌面通知"
          />
        </SettingRow>
        {hint ? (
          <p className="siu-group-hint is-warning" role="status">
            {hint}
          </p>
        ) : null}
      </SettingsGroup>

      <SettingsGroup title="界面字号">
        <SettingRow
          title="字号档位"
          description="调整 WebUI 正文字号档位，保存后供各面板读取。"
        >
          <Segmented
            value={settings.fontSize}
            onChange={(value) => update({ fontSize: value })}
            ariaLabel="字号档位"
            options={[
              { value: 'compact', label: '紧凑', hint: '12px' },
              { value: 'default', label: '标准', hint: '13px' },
              { value: 'large', label: '宽松', hint: '14px' },
            ]}
          />
        </SettingRow>
      </SettingsGroup>
    </>
  );
}

function AppearanceSection({
  settings,
  update,
}: {
  settings: WebUISettings;
  update: SettingsPatch;
}) {
  return (
    <>
      <SettingsGroup title="主题模式" description="选择后立即切换整个页面主题。">
        <div className="siu-group-body">
          <div className="siu-theme-grid" role="radiogroup" aria-label="主题模式">
            {THEME_OPTIONS.map((option) => {
              const active = settings.theme === option.id;
              return (
                <button
                  key={option.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  className={`siu-theme-card${active ? ' is-active' : ''}`}
                  onClick={() => update({ theme: option.id })}
                >
                  <ThemeSwatch theme={option.id} />
                  <span className="siu-theme-card-copy">
                    <span className="siu-theme-card-label">{option.label}</span>
                    <span className="siu-theme-card-hint">{option.hint}</span>
                  </span>
                </button>
              );
            })}
          </div>
        </div>
      </SettingsGroup>

      <SettingsGroup title="实时预览" description="预览文字、边框、输入框与按钮在当前主题下的效果。">
        <div className="siu-group-body">
          <LivePreview theme={settings.theme} fontSize={settings.fontSize} />
        </div>
      </SettingsGroup>
    </>
  );
}

function EngineSection({
  settings,
  update,
  bootstrap,
  bootLoading,
  bootError,
  onRetryBootstrap,
}: {
  settings: WebUISettings;
  update: SettingsPatch;
  bootstrap: BootstrapData | null;
  bootLoading: boolean;
  bootError: string | null;
  onRetryBootstrap: () => void;
}) {
  const customInputRef = useRef<HTMLInputElement>(null);
  const models = bootstrap?.models ?? [];

  const groupedModels = useMemo(() => {
    const groups = new Map<string, ModelOption[]>();
    for (const model of models) {
      const group = model.group || '其他';
      const list = groups.get(group) ?? [];
      list.push(model);
      groups.set(group, list);
    }
    return Array.from(groups.entries());
  }, [models]);

  const modelIds = useMemo(() => new Set(models.map((model) => model.id)), [models]);
  const selectedKnown = modelIds.has(settings.defaultLeadModel);
  const selectValue =
    settings.defaultLeadModel === ''
      ? ''
      : selectedKnown
        ? settings.defaultLeadModel
        : '__custom__';

  const handleModelSelect = (event: ChangeEvent<HTMLSelectElement>) => {
    const value = event.target.value;
    if (value === '__custom__') {
      if (selectedKnown) update({ defaultLeadModel: '' });
      if (typeof window !== 'undefined') {
        window.requestAnimationFrame(() => customInputRef.current?.focus());
      }
      return;
    }
    update({ defaultLeadModel: value });
  };

  return (
    <>
      <SettingsGroup title="默认主线程 Agent" description="新建项目或主线程时优先使用该 Agent，项目可单独覆盖。">
        <div className="siu-group-body">
          <div className="siu-agent-grid" role="radiogroup" aria-label="默认主线程 Agent">
            {AGENTS.map((agent) => {
              const active = settings.defaultLeadAgent === agent.id;
              return (
                <button
                  key={agent.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  className={`siu-agent-option${active ? ' is-active' : ''}`}
                  data-agent={agent.id}
                  onClick={() => update({ defaultLeadAgent: agent.id })}
                >
                  <span className="siu-agent-dot" aria-hidden="true" />
                  <span>{agent.label}</span>
                </button>
              );
            })}
          </div>
        </div>
      </SettingsGroup>

      <SettingsGroup
        title="默认模型"
        description="模型列表来自 getBootstrap().models，可按分组选择或手动输入自定义模型名。"
      >
        <div className="siu-group-body">
          {bootLoading && !bootstrap ? (
            <div className="siu-inline-state">正在读取模型列表…</div>
          ) : null}
          {bootError ? (
            <div className="siu-inline-state is-error">
              读取模型列表失败：{bootError}{' '}
              <button type="button" className="siu-link-button" onClick={onRetryBootstrap}>
                重试
              </button>
            </div>
          ) : null}
          <div className="siu-field-stack">
            <div className="siu-field">
              <label className="siu-field-label" htmlFor="siu-default-model-select">
                模型下拉（按分组）
              </label>
              <select
                id="siu-default-model-select"
                className="siu-select siu-select-wide"
                value={selectValue}
                onChange={handleModelSelect}
                disabled={bootLoading && !bootstrap}
              >
                <option value="">跟随 Agent 默认</option>
                {groupedModels.map(([group, list]) => (
                  <optgroup key={group} label={group}>
                    {list.map((model) => (
                      <option key={model.id} value={model.id}>
                        {model.label}
                      </option>
                    ))}
                  </optgroup>
                ))}
                <option value="__custom__">自定义模型名…</option>
              </select>
            </div>
            <div className="siu-field">
              <label className="siu-field-label" htmlFor="siu-default-model-input">
                或手动输入模型名
              </label>
              <input
                ref={customInputRef}
                id="siu-default-model-input"
                className="siu-input siu-input-wide"
                type="text"
                value={settings.defaultLeadModel}
                onChange={(event) => update({ defaultLeadModel: event.target.value })}
                placeholder="例如 claude-sonnet-4-5"
                spellCheck={false}
                autoComplete="off"
              />
            </div>
          </div>
          {!bootLoading && !bootError && models.length === 0 ? (
            <p className="siu-field-hint">暂无可用模型列表，可直接手动输入模型名。</p>
          ) : null}
        </div>
      </SettingsGroup>

      <SettingsGroup title="主对话行为">
        <SettingRow
          title="composer 上方显示活跃子线程条"
          description="在主对话输入框上方展示正在运行的子线程状态条，便于快速了解后台进展。"
        >
          <Switch
            checked={settings.showWorkingStrip}
            onChange={(next) => update({ showWorkingStrip: next })}
            label="composer 上方显示活跃子线程条"
          />
        </SettingRow>
        <SettingRow
          title="主对话防阻塞守卫"
          description="作为本地偏好保存：当主对话等待子线程或工具结果时启用防阻塞策略，避免主线程长时间卡住。服务端接入后读取此偏好。"
        >
          <Switch
            checked={settings.guardMainLoop}
            onChange={(next) => update({ guardMainLoop: next })}
            label="主对话防阻塞守卫"
          />
        </SettingRow>
      </SettingsGroup>
    </>
  );
}

function ContextSection({
  settings,
  update,
  apiRef,
  bootstrap,
  bootLoading,
  bootError,
  onRetryBootstrap,
  onOpenContext,
}: {
  settings: WebUISettings;
  update: SettingsPatch;
  apiRef: { current: ApiBridge | undefined };
  bootstrap: BootstrapData | null;
  bootLoading: boolean;
  bootError: string | null;
  onRetryBootstrap: () => void;
  onOpenContext?: (projectId: string) => void;
}) {
  const [projectId, setProjectId] = useState('');
  const [context, setContext] = useState<ContextData | null>(null);
  const [contextLoading, setContextLoading] = useState(false);
  const [contextError, setContextError] = useState<string | null>(null);
  const [refreshTick, setRefreshTick] = useState(0);
  const seqRef = useRef(0);

  useEffect(() => {
    const projects = bootstrap?.projects ?? [];
    if (projects.length === 0) {
      setProjectId('');
      return;
    }
    setProjectId((prev) => {
      if (prev && projects.some((project) => project.id === prev)) return prev;
      const active = bootstrap?.activeProjectId;
      if (active && projects.some((project) => project.id === active)) return active;
      return projects[0].id;
    });
  }, [bootstrap]);

  useEffect(() => {
    const api = apiRef.current;
    if (!api) {
      setContext(null);
      setContextLoading(false);
      setContextError('未找到 ApiBridge，无法读取项目记忆。');
      return;
    }
    if (!projectId) {
      setContext(null);
      setContextLoading(false);
      setContextError(null);
      return;
    }
    let cancelled = false;
    const seq = ++seqRef.current;
    setContextLoading(true);
    setContextError(null);
    api
      .getContext({ projectId })
      .then((data) => {
        if (cancelled || seq !== seqRef.current) return;
        setContext(data);
      })
      .catch((err: unknown) => {
        if (cancelled || seq !== seqRef.current) return;
        setContextError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled && seq === seqRef.current) setContextLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [projectId, refreshTick, apiRef]);

  const projects = bootstrap?.projects ?? [];
  const recentNotes = useMemo(() => {
    if (!context) return [];
    return [...context.notes]
      .sort((a, b) => {
        const ta = Date.parse(a.updatedAt ?? a.createdAt ?? '') || 0;
        const tb = Date.parse(b.updatedAt ?? b.createdAt ?? '') || 0;
        return tb - ta;
      })
      .slice(0, 3);
  }, [context]);

  const renderNoteBody = (note: MemoryNote) => (
    <>
      <span className="siu-memory-text">{note.text}</span>
      <span className="siu-memory-meta">
        {note.pinned ? <span className="siu-memory-pin">置顶</span> : null}
        <span>{note.source}</span>
      </span>
    </>
  );

  return (
    <>
      <SettingsGroup
        title="当前项目记忆概览"
        description="来自 bridge.getContext({ projectId }) 的实时数据，展示最近 3 条记忆摘要。"
      >
        <div className="siu-group-body">
          {bootLoading && !bootstrap ? (
            <div className="siu-inline-state">正在读取项目列表…</div>
          ) : null}
          {bootError ? (
            <div className="siu-inline-state is-error">
              读取项目失败：{bootError}{' '}
              <button type="button" className="siu-link-button" onClick={onRetryBootstrap}>
                重试
              </button>
            </div>
          ) : null}
          {!bootError ? (
            <div className="siu-field">
              <label className="siu-field-label" htmlFor="siu-context-project-select">
                项目
              </label>
              <select
                id="siu-context-project-select"
                className="siu-select siu-select-wide"
                value={projectId}
                onChange={(event) => setProjectId(event.target.value)}
                disabled={projects.length === 0}
              >
                {projects.length === 0 ? <option value="">暂无项目</option> : null}
                {projects.map((project) => (
                  <option key={project.id} value={project.id}>
                    {project.name}
                    {project.archived ? '（已归档）' : ''}
                    {project.machine ? ` · ${project.machine}` : ''}
                  </option>
                ))}
              </select>
            </div>
          ) : null}

          <div className="siu-memory-overview">
            {contextLoading ? (
              <div className="siu-inline-state">正在读取记忆概览…</div>
            ) : contextError ? (
              <div className="siu-inline-state is-error">
                读取记忆失败：{contextError}{' '}
                <button
                  type="button"
                  className="siu-link-button"
                  onClick={() => setRefreshTick((tick) => tick + 1)}
                >
                  重试
                </button>
              </div>
            ) : context ? (
              <>
                <div className="siu-memory-summary">
                  <span className="siu-memory-count">{context.notes.length}</span>
                  <span className="siu-memory-unit">条长期记忆</span>
                  <span className="siu-memory-sep">·</span>
                  <span className="siu-memory-unit">{context.files.length} 个 Context 文件</span>
                </div>
                {recentNotes.length === 0 ? (
                  <div className="siu-inline-state">当前项目暂无记忆。</div>
                ) : (
                  <ul className="siu-memory-list">
                    {recentNotes.map((note) => (
                      <li key={note.id}>
                        {onOpenContext ? (
                          <button
                            type="button"
                            className="siu-memory-item is-clickable"
                            onClick={() => onOpenContext(projectId)}
                            title={note.text}
                          >
                            {renderNoteBody(note)}
                          </button>
                        ) : (
                          <div className="siu-memory-item" title={note.text}>
                            {renderNoteBody(note)}
                          </div>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                {onOpenContext ? (
                  <div className="siu-memory-actions">
                    <button
                      type="button"
                      className="siu-link-button"
                      onClick={() => onOpenContext(projectId)}
                    >
                      在 Context 面板查看全部 →
                    </button>
                  </div>
                ) : null}
              </>
            ) : (
              <div className="siu-inline-state">请选择项目查看记忆概览。</div>
            )}
          </div>
        </div>
      </SettingsGroup>

      <SettingsGroup title="长期记忆整理">
        <SettingRow
          title="自动整理长期记忆"
          description="定期整理并压缩长期记忆条目，减少冗余上下文。"
        >
          <Switch
            checked={settings.autoTidyMemory}
            onChange={(next) => update({ autoTidyMemory: next })}
            label="自动整理长期记忆"
          />
        </SettingRow>
        <SettingRow title="整理间隔" description="自动整理任务的执行周期。">
          <select
            className="siu-select"
            value={String(settings.tidyIntervalMin)}
            onChange={(event) => update({ tidyIntervalMin: Number(event.target.value) })}
            aria-label="整理间隔"
          >
            <option value="15">每 15 分钟</option>
            <option value="30">每 30 分钟</option>
            <option value="60">每 60 分钟</option>
          </select>
        </SettingRow>
        <p className="siu-group-hint">
          自动整理需要服务端定时任务支持；当前前端仅保存偏好，间隔值仅支持 15 / 30 / 60 分钟。
        </p>
      </SettingsGroup>

      <div className="siu-note-box">
        <strong>存储说明：</strong>
        项目选择、自动整理开关与间隔保存在浏览器 localStorage（
        <code>superiu.webui.settings</code>）；记忆条数、摘要与 Context 文件来自服务端{' '}
        <code>getContext</code>。自动整理执行与记忆持久化需要服务端支持。
      </div>
    </>
  );
}

function ConnectionSection({
  settings,
  update,
  apiRef,
  bootstrap,
  bootLoading,
  bootError,
  lastTest,
  onRetest,
}: {
  settings: WebUISettings;
  update: SettingsPatch;
  apiRef: { current: ApiBridge | undefined };
  bootstrap: BootstrapData | null;
  bootLoading: boolean;
  bootError: string | null;
  lastTest: { ok: boolean; ms: number; message?: string } | null;
  onRetest: () => void;
}) {
  const [confirmReset, setConfirmReset] = useState(false);
  const [resetDone, setResetDone] = useState(false);
  const apiAvailable = Boolean(apiRef.current);
  const connection = bootstrap?.connection;

  let dotClass = 'siu-status-dot';
  let statusLabel = '未连接';
  if (!apiAvailable) {
    dotClass += ' is-offline';
    statusLabel = '未注入 ApiBridge';
  } else if (bootLoading && !bootstrap) {
    dotClass += ' is-pending';
    statusLabel = '正在检测…';
  } else if (connection?.ok) {
    dotClass += ' is-online';
    statusLabel = '在线';
  } else if (connection || bootError) {
    dotClass += ' is-offline';
    statusLabel = '离线';
  } else {
    dotClass += ' is-offline';
    statusLabel = '未知';
  }

  const connectionDetail =
    connection?.label ??
    (bootError
      ? `连接失败：${bootError}`
      : apiAvailable
        ? '尚未获取连接信息'
        : '未找到 window.superiu 或 bridge 属性');

  const handleConfirmReset = () => {
    update({ ...DEFAULT_SETTINGS });
    setConfirmReset(false);
    setResetDone(true);
  };

  return (
    <>
      <SettingsGroup title="RPC / 连接状态">
        <div className="siu-connection-status">
          <span className={dotClass} aria-hidden="true" />
          <div className="siu-connection-copy">
            <div className="siu-connection-title">
              <span>{statusLabel}</span>
              {connection?.serverName ? (
                <span className="siu-connection-server">{connection.serverName}</span>
              ) : null}
            </div>
            <div className="siu-connection-label">{connectionDetail}</div>
          </div>
        </div>
      </SettingsGroup>

      <SettingsGroup title="服务端地址">
        <SettingRow
          title="serverAddr"
          description="仅保存在浏览器 localStorage，供桌面端或连接层读取；不会自动修改当前 RPC 连接。"
        >
          <input
            className="siu-input siu-input-wide"
            type="text"
            value={settings.serverAddr}
            onChange={(event) => update({ serverAddr: event.target.value })}
            placeholder="http://127.0.0.1:7842"
            spellCheck={false}
            autoComplete="off"
            aria-label="服务端地址"
          />
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup title="连接测试与维护">
        <SettingRow
          title="重新测试连接"
          description="再次调用 bridge.getBootstrap()，检查 RPC 是否可用并记录耗时。"
        >
          <button type="button" className="siu-button" onClick={onRetest} disabled={bootLoading}>
            {bootLoading ? '正在测试…' : '重新测试连接'}
          </button>
        </SettingRow>
        {lastTest ? (
          <div
            className={`siu-test-result ${lastTest.ok ? 'is-ok' : 'is-fail'}`}
            role="status"
          >
            <span className="siu-test-dot" aria-hidden="true" />
            <span>
              {lastTest.ok ? '连接成功' : '连接失败'} · {lastTest.ms} ms
              {lastTest.message ? ` · ${lastTest.message}` : ''}
            </span>
          </div>
        ) : null}
        <div className="siu-setting-row">
          <div className="siu-setting-copy">
            <div className="siu-setting-title">恢复默认设置</div>
            <div className="siu-setting-desc">
              将全部本地设置重置为默认值（包括主题、字号、通知与连接地址）。
            </div>
          </div>
          <div className="siu-setting-control">
            {confirmReset ? null : (
              <button
                type="button"
                className="siu-button siu-button-ghost"
                onClick={() => {
                  setConfirmReset(true);
                  setResetDone(false);
                }}
              >
                恢复默认设置
              </button>
            )}
          </div>
        </div>
        {confirmReset ? (
          <div className="siu-confirm-box" role="alertdialog" aria-label="恢复默认设置？">
            <span>将重置主题、字号、通知与连接地址等本地设置。</span>
            <div className="siu-confirm-actions">
              <button
                type="button"
                className="siu-button siu-button-ghost"
                onClick={() => setConfirmReset(false)}
              >
                保留设置
              </button>
              <button
                type="button"
                className="siu-button siu-button-danger"
                onClick={handleConfirmReset}
              >
                恢复默认设置
              </button>
            </div>
          </div>
        ) : null}
        {resetDone ? (
          <p className="siu-group-hint is-success" role="status">
            已恢复默认设置。
          </p>
        ) : null}
      </SettingsGroup>
    </>
  );
}

export function SettingsModal({
  open,
  onClose,
  bridge,
  initialSection,
  onOpenContext,
}: SettingsModalProps) {
  const [settings, update] = useSettings();
  const [section, setSection] = useState<SettingsSection>(initialSection ?? 'general');
  const [bootstrap, setBootstrap] = useState<BootstrapData | null>(null);
  const [bootLoading, setBootLoading] = useState(false);
  const [bootError, setBootError] = useState<string | null>(null);
  const [lastTest, setLastTest] = useState<{
    ok: boolean;
    ms: number;
    message?: string;
  } | null>(null);
  const bootSeq = useRef(0);
  const dialogRef = useRef<HTMLDivElement>(null);

  const api = bridge ?? (typeof window !== 'undefined' ? window.superiu : undefined);
  const apiRef = useRef<ApiBridge | undefined>(api);
  useEffect(() => {
    apiRef.current = api;
  }, [api]);

  const fetchBootstrap = useCallback(async () => {
    const seq = ++bootSeq.current;
    const start = nowMs();
    const currentApi = apiRef.current;
    if (!currentApi) {
      setBootstrap(null);
      setBootLoading(false);
      setBootError('未找到 ApiBridge');
      setLastTest({ ok: false, ms: 0, message: '未找到 ApiBridge' });
      return;
    }
    setBootLoading(true);
    setBootError(null);
    try {
      const data = await currentApi.getBootstrap();
      if (seq !== bootSeq.current) return;
      const ms = Math.max(0, Math.round(nowMs() - start));
      setBootstrap(data);
      const ok = data.connection?.ok !== false;
      setLastTest({
        ok,
        ms,
        message: ok ? undefined : data.connection?.label || '连接不可用',
      });
    } catch (err: unknown) {
      if (seq !== bootSeq.current) return;
      const ms = Math.max(0, Math.round(nowMs() - start));
      const message = err instanceof Error ? err.message : String(err);
      setBootError(message);
      setLastTest({ ok: false, ms, message });
    } finally {
      if (seq === bootSeq.current) setBootLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    setSection(initialSection ?? 'general');
  }, [open, initialSection]);

  useEffect(() => {
    if (!open) return;
    void fetchBootstrap();
  }, [open, fetchBootstrap]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  useEffect(() => {
    if (!open || typeof document === 'undefined') return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = previous;
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    dialogRef.current?.focus({ preventScroll: true });
  }, [open]);

  const handleOpenContext = useCallback(
    (projectId: string) => {
      onOpenContext?.(projectId);
      if (onOpenContext) onClose();
    },
    [onOpenContext, onClose],
  );

  if (!open) return null;

  const meta = SECTIONS.find((item) => item.id === section) ?? SECTIONS[0];

  return (
    <div
      className="siu-settings-overlay"
      role="presentation"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        className="siu-settings-modal"
        role="dialog"
        aria-modal="true"
        aria-label="设置"
        tabIndex={-1}
      >
        <aside className="siu-settings-sidebar">
          <div className="siu-sidebar-head">
            <div className="siu-sidebar-title">设置</div>
            <div className="siu-sidebar-subtitle">SuperIU WebUI</div>
          </div>
          <nav className="siu-settings-nav" aria-label="设置分类">
            {SECTIONS.map((item) => (
              <button
                key={item.id}
                type="button"
                className={`siu-nav-item${section === item.id ? ' is-active' : ''}`}
                aria-current={section === item.id ? 'page' : undefined}
                onClick={() => setSection(item.id)}
              >
                <span className="siu-nav-icon">
                  <Icon name={item.id} size={16} />
                </span>
                <span className="siu-nav-label">{item.label}</span>
                {item.en ? <span className="siu-nav-en">{item.en}</span> : null}
              </button>
            ))}
          </nav>
        </aside>

        <div className="siu-settings-main">
          <header className="siu-settings-header">
            <div className="siu-settings-heading">
              <h2 className="siu-settings-title">{meta.title}</h2>
              <p className="siu-settings-subtitle">{meta.description}</p>
            </div>
            <button
              type="button"
              className="siu-icon-button"
              onClick={onClose}
              aria-label="关闭设置"
            >
              <Icon name="close" size={18} />
            </button>
          </header>

          <div className="siu-settings-content" role="region" aria-label={meta.label}>
            {section === 'general' ? <GeneralSection settings={settings} update={update} /> : null}
            {section === 'appearance' ? (
              <AppearanceSection settings={settings} update={update} />
            ) : null}
            {section === 'engine' ? (
              <EngineSection
                settings={settings}
                update={update}
                bootstrap={bootstrap}
                bootLoading={bootLoading}
                bootError={bootError}
                onRetryBootstrap={() => void fetchBootstrap()}
              />
            ) : null}
            {section === 'context' ? (
              <ContextSection
                settings={settings}
                update={update}
                apiRef={apiRef}
                bootstrap={bootstrap}
                bootLoading={bootLoading}
                bootError={bootError}
                onRetryBootstrap={() => void fetchBootstrap()}
                onOpenContext={onOpenContext ? handleOpenContext : undefined}
              />
            ) : null}
            {section === 'connection' ? (
              <ConnectionSection
                settings={settings}
                update={update}
                apiRef={apiRef}
                bootstrap={bootstrap}
                bootLoading={bootLoading}
                bootError={bootError}
                lastTest={lastTest}
                onRetest={() => void fetchBootstrap()}
              />
            ) : null}
          </div>

          <footer className="siu-settings-footer">
            <span className="siu-footer-check" aria-hidden="true">
              <Icon name="check" size={14} />
            </span>
            <span>设置自动保存在本地</span>
          </footer>
        </div>
      </div>
    </div>
  );
}

export default SettingsModal;
