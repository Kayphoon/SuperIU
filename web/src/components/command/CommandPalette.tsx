import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
} from 'react';
import type { ApiBridge, BootstrapData, Project, WorkerThread } from '../../api/types';
import { ShortcutsModal } from './ShortcutsModal';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
import './CommandPalette.css';

export interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  bridge?: ApiBridge;
  onSelectChat?: (projectId: string, threadId?: string) => void;
  onSelectView?: (view: 'inbox' | 'board') => void;
  onOpenPanel?: (tab: 'tasks' | 'context' | 'diff') => void;
  onNewProject?: () => void;
  onOpenSettings?: () => void;
  onToggleTheme?: () => void;
}

/* -------------------------------------------------------------------------- */
/* Lightweight pinyin support + fuzzy subsequence matcher                     */
/* -------------------------------------------------------------------------- */

const PINYIN_RAW = `
  新:xin 建:jian 需:xu 求:qiu 切:qie 换:huan 深:shen 色:se 浅:qian 主:zhu 题:ti
  打:da 开:kai 拍:pai 板:ban 收:shou 件:jian 箱:xiang 四:si 列:lie 看:kan 上:shang 下:xia
  文:wen 面:mian 任:ren 务:wu 差:cha 异:yi 项:xiang 目:mu 设:she 置:zhi 查:cha 快:kuai
  捷:jie 键:jian 帮:bang 助:zhu 搜:sou 索:suo 输:shu 入:ru 标:biao 创:chuang 取:qu 消:xiao
  未:wei 找:zhao 到:dao 匹:pi 配:pei 选:xuan 择:ze 空:kong 闲:xian 完:wan 成:cheng 进:jin
  行:xing 错:cuo 误:wu 等:deng 待:dai 确:que 认:ren 中:zhong 断:duan 连:lian 接:jie 服:fu
  器:qi 本:ben 机:ji 远:yuan 程:cheng 栏:lan 侧:ce 右:you 左:zuo 闭:bi 发:fa 送:song 息:xi
  局:ju 命:ming 令:ling 图:tu 记:ji 忆:yi 笔:bi 整:zheng 理:li 交:jiao 互:hu 计:ji 变:bian
  量:liang 与:yu 暗:an 适:shi 导:dao 航:hang 焦:jiao 点:dian 陷:xian 阱:jing 拖:tuo 拽:zhuai
  排:pai 序:xu 预:yu 览:lan 统:tong 一:yi 渲:xuan 染:ran 多:duo 派:pai 工:gong 调:diao 度:du
  案:an 校:jiao 对:dui 折:zhe 叠:die 动:dong 效:xiao 核:he 心:xin 前:qian 端:duan 台:tai
  智:zhi 能:neng 体:ti 实:shi 验:yan 室:shi 超:chao 级:ji 手:shou 平:ping 安:an 全:quan
  性:xing 测:ce 试:shi 移:yi 桌:zhuo 应:ying 用:yong 管:guan 发:fa 布:bu 署:shu 监:jian
  控:kong 日:ri 志:zhi 同:tong 步:bu 缓:huan 存:cun 口:kou 协:xie 议:yi 网:wang 络:luo
  算:suan 法:fa 模:mo 型:xing 训:xun 练:lian 推:tui 评:ping 估:gu 优:you 化:hua 重:chong
  构:gou 修:xiu 复:fu 迁:qian 升:sheng 集:ji 插:cha 扩:kuo 展:zhan 脚:jiao 自:zi 流:liu
  水:shui 线:xian 代:dai 码:ma 仓:cang 库:ku 分:fen 支:zhi 合:he 并:bing 提:ti 审:shen
  反:fan 馈:kui 讨:tao 论:lun 规:gui 则:ze 权:quan 限:xian 户:hu 团:tuan 队:dui 员:yuan
  通:tong 知:zhi 邮:you 历:li 时:shi 间:jian 版:ban 更:geng 装:zhuang 启:qi 停:ting 止:zhi
  运:yun 编:bian 译:yi 包:bao 检:jian 证:zheng 析:xi 报:bao 告:gao 指:zhi 仪:yi 视:shi
  详:xiang 情:qing 概:gai 首:shou 页:ye 作:zuo 偏:pian 好:hao 外:wai 观:guan 语:yu 言:yan
  筛:shai 刷:shua 出:chu 删:shan 除:chu 辑:ji 保:bao 制:zhi 粘:zhan 贴:tie 撤:che 退:tui
  登:deng 录:lu 注:zhu 账:zhang 个:ge 人:ren 头:tou 像:xiang 关:guan 于:yu 教:jiao 学:xue
  档:dang 系:xi 数:shu 据:ju 加:jia 减:jian 显:xian 隐:yin 藏:cang 私:si 密:mi 钥:yao
  匙:shi 锁:suo 印:yin 载:zai 传:chuan 速:su 字:zi 大:da 小:xiao 号:hao 样:yang 式:shi
  顶:ding 部:bu 底:di 弹:dan 窗:chuang 浮:fu 层:ceng 边:bian 距:ju 圆:yuan 角:jiao 阴:yin
  影:ying 透:tou 明:ming 毛:mao 玻:bo 璃:li 态:tai 过:guo 渡:du 画:hua 颜:yan 要:yao 次:ci
  背:bei 景:jing 框:kuang 按:an 钮:niu 链:lian 卡:ka 片:pian 签:qian 格:ge 组:zu 具:ju
  抽:chou 屉:ti 起:qi 滤:lv 降:jiang 签:qian
`;

const PINYIN: Record<string, string> = {};
for (const entry of PINYIN_RAW.trim().split(/\s+/)) {
  const [char, pinyin] = entry.split(':');
  if (char && pinyin) PINYIN[char] = pinyin;
}

interface MatchResult {
  score: number;
  indices: number[];
}

interface RawMatch {
  score: number;
  positions: number[];
}

function isBoundaryChar(previous: string | undefined): boolean {
  if (previous === undefined) return true;
  return previous === ' ' || previous === '-' || previous === '_' || previous === '/' || previous === '.' || previous === '·' || previous === ':' || previous === '(';
}

function subsequenceScore(query: string, searchable: string, indexMap: number[] | null): RawMatch | null {
  const m = query.length;
  const n = searchable.length;
  if (m === 0) return { score: 0, positions: [] };
  if (n === 0 || m > n) return null;

  const first = new Array<number>(n).fill(Number.NEGATIVE_INFINITY);
  for (let j = 0; j < n; j++) {
    if (searchable[j] !== query[0]) continue;
    first[j] =
      10 +
      (j === 0 ? 30 : 0) +
      (isBoundaryChar(j > 0 ? searchable[j - 1] : undefined) ? 8 : 0) -
      j * 0.5;
  }

  const parents: number[][] = [new Array<number>(n).fill(-1)];
  let prev = first;

  for (let i = 1; i < m; i++) {
    const cur = new Array<number>(n).fill(Number.NEGATIVE_INFINITY);
    const parent = new Array<number>(n).fill(-1);
    let bestNonContiguousValue = Number.NEGATIVE_INFINITY;
    let bestNonContiguousPos = -1;

    for (let j = 0; j < n; j++) {
      const candidate = j - 2;
      if (candidate >= 0 && prev[candidate] > Number.NEGATIVE_INFINITY) {
        const value = prev[candidate] + candidate * 1.5;
        if (value > bestNonContiguousValue) {
          bestNonContiguousValue = value;
          bestNonContiguousPos = candidate;
        }
      }

      if (searchable[j] !== query[i]) continue;

      let best = Number.NEGATIVE_INFINITY;
      let from = -1;
      const boundaryBonus = isBoundaryChar(j > 0 ? searchable[j - 1] : undefined) ? 8 : 0;

      if (j > 0 && prev[j - 1] > Number.NEGATIVE_INFINITY) {
        const contiguousScore = prev[j - 1] + 10 + 15 + boundaryBonus;
        if (contiguousScore > best) {
          best = contiguousScore;
          from = j - 1;
        }
      }

      if (bestNonContiguousPos >= 0) {
        const scatteredScore = bestNonContiguousValue - (j - 1) * 1.5 + 10 + boundaryBonus;
        if (scatteredScore > best) {
          best = scatteredScore;
          from = bestNonContiguousPos;
        }
      }

      if (best > Number.NEGATIVE_INFINITY) {
        cur[j] = best;
        parent[j] = from;
      }
    }

    parents.push(parent);
    prev = cur;
  }

  let end = -1;
  let bestScore = Number.NEGATIVE_INFINITY;
  for (let j = 0; j < n; j++) {
    if (prev[j] > bestScore) {
      bestScore = prev[j];
      end = j;
    }
  }
  if (end < 0 || bestScore === Number.NEGATIVE_INFINITY) return null;

  const positions = new Array<number>(m);
  let cursor = end;
  for (let i = m - 1; i >= 0; i--) {
    positions[i] = cursor;
    if (i > 0) {
      cursor = parents[i][cursor];
      if (cursor < 0) return null;
    }
  }

  const mapped = indexMap ? positions.map((position) => indexMap[position] ?? position) : positions;
  return { score: bestScore, positions: mapped };
}

function fuzzyMatch(rawQuery: string, text: string): MatchResult | null {
  const query = rawQuery.trim().toLowerCase();
  if (!query) return { score: 0, indices: [] };

  const chars = Array.from(text);
  if (chars.length === 0) return null;

  let originalSearchable = '';
  const originalMap: number[] = [];
  let pinyinSearchable = '';
  const pinyinMap: number[] = [];

  chars.forEach((char, index) => {
    const lower = char.toLowerCase();
    for (const unit of Array.from(lower)) {
      originalSearchable += unit;
      originalMap.push(index);
    }

    const pinyin = /^[a-zA-Z0-9]$/.test(char) ? lower : PINYIN[char] ?? lower;
    for (const unit of Array.from(pinyin)) {
      pinyinSearchable += unit;
      pinyinMap.push(index);
    }
  });

  const candidates: RawMatch[] = [];
  const originalMatch = subsequenceScore(query, originalSearchable, originalMap);
  if (originalMatch) candidates.push(originalMatch);
  const pinyinMatch = subsequenceScore(query, pinyinSearchable, pinyinMap);
  if (pinyinMatch) candidates.push(pinyinMatch);

  if (candidates.length === 0) return null;
  candidates.sort((a, b) => b.score - a.score);
  const best = candidates[0];
  const indices = Array.from(new Set(best.positions)).sort((a, b) => a - b);
  return { score: best.score, indices };
}

/* -------------------------------------------------------------------------- */
/* Icons                                                                      */
/* -------------------------------------------------------------------------- */

const iconProps = {
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.8,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
  className: 'siu-icon',
};

function SearchIcon() {
  return (
    <svg {...iconProps}>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.6-3.6" />
    </svg>
  );
}

function FolderIcon() {
  return (
    <svg {...iconProps}>
      <path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z" />
    </svg>
  );
}

function PlusIcon() {
  return (
    <svg {...iconProps}>
      <path d="M12 5v14M5 12h14" />
    </svg>
  );
}

function MoonIcon() {
  return (
    <svg {...iconProps}>
      <path d="M20 14.5A8.5 8.5 0 0 1 9.5 4 8.5 8.5 0 1 0 20 14.5Z" />
    </svg>
  );
}

function InboxIcon() {
  return (
    <svg {...iconProps}>
      <path d="M4 13.5 6.2 6a2 2 0 0 1 1.9-1.5h7.8A2 2 0 0 1 17.8 6L20 13.5" />
      <path d="M4 13.5h4.5l1.2 2.2h4.6l1.2-2.2H20v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z" />
    </svg>
  );
}

function BoardIcon() {
  return (
    <svg {...iconProps}>
      <rect x="3.5" y="4.5" width="17" height="15" rx="2.5" />
      <path d="M9.2 4.5v15M14.8 4.5v15" />
    </svg>
  );
}

function ContextIcon() {
  return (
    <svg {...iconProps}>
      <path d="M6 3.5h7l5 5v12H6z" />
      <path d="M13 3.5v5h5M9 13h6M9 16.5h4" />
    </svg>
  );
}

function TasksIcon() {
  return (
    <svg {...iconProps}>
      <path d="M9 6.5h11M9 12h11M9 17.5h11" />
      <path d="m3.5 6.5 1.2 1.2 2-2M3.5 12l1.2 1.2 2-2M3.5 17.5l1.2 1.2 2-2" />
    </svg>
  );
}

function DiffIcon() {
  return (
    <svg {...iconProps}>
      <path d="M7 4v16M17 4v16M4.5 7H9M15 17h4.5M15 7h2M7 17h2" />
    </svg>
  );
}

function FolderPlusIcon() {
  return (
    <svg {...iconProps}>
      <path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z" />
      <path d="M12 11v5M9.5 13.5h5" />
    </svg>
  );
}

function SettingsIcon() {
  return (
    <svg {...iconProps}>
      <circle cx="12" cy="12" r="3.2" />
      <path d="M19.4 13.5a7.6 7.6 0 0 0 0-3l1.5-1.1-1.8-3.1-1.8.7a7.5 7.5 0 0 0-2.6-1.5L14.4 3h-3.6l-.3 2.5a7.5 7.5 0 0 0-2.6 1.5l-1.8-.7-1.8 3.1 1.5 1.1a7.6 7.6 0 0 0 0 3L4.3 15l1.8 3.1 1.8-.7a7.5 7.5 0 0 0 2.6 1.5l.3 2.5h3.6l.3-2.5a7.5 7.5 0 0 0 2.6-1.5l1.8.7 1.8-3.1z" />
    </svg>
  );
}

function KeyboardIcon() {
  return (
    <svg {...iconProps}>
      <rect x="2.5" y="5" width="19" height="14" rx="3" />
      <path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M10 13h.01M14 13h.01M18 13h.01M8 16.5h8" />
    </svg>
  );
}

/* -------------------------------------------------------------------------- */
/* Item model + helpers                                                       */
/* -------------------------------------------------------------------------- */

interface PaletteItem {
  key: string;
  group: 'commands' | 'projects' | 'threads';
  title: string;
  subtitle?: string;
  keywords?: string;
  icon: ReactNode;
  meta?: ReactNode;
  badge?: ReactNode;
  updatedAt?: string;
  run: () => void;
}

interface CommandDef {
  id: string;
  title: string;
  subtitle?: string;
  keywords: string;
  icon: ReactNode;
  run: () => void;
}

interface ScoredItem {
  item: PaletteItem;
  score: number;
  titleMatch: MatchResult | null;
  subtitleMatch: MatchResult | null;
  index: number;
}

interface ScoredGroup {
  key: string;
  label: string;
  items: ScoredItem[];
}

const STATUS_LABELS: Record<string, string> = {
  working: '进行中',
  idle: '空闲',
  done: '完成',
  error: '错误',
  needs_input: '待确认',
  unknown: '未知',
};

function statusLabel(status?: string): string {
  if (!status) return '空闲';
  return STATUS_LABELS[status] ?? '未知';
}

function statusModifier(status?: string): string {
  if (status && status in STATUS_LABELS) return status;
  return 'idle';
}

function agentModifier(agent?: string): string {
  switch ((agent ?? '').toLowerCase()) {
    case 'claude':
      return 'siu-agent--claude';
    case 'codex':
      return 'siu-agent--codex';
    case 'pi':
      return 'siu-agent--pi';
    case 'agy':
      return 'siu-agent--agy';
    default:
      return 'siu-agent--default';
  }
}

function Highlight({ text, indices }: { text: string; indices?: number[] }) {
  if (!indices || indices.length === 0) return <>{text}</>;
  const chars = Array.from(text);
  const marked = new Set(indices);
  const nodes: ReactNode[] = [];
  let cursor = 0;
  while (cursor < chars.length) {
    const isMarked = marked.has(cursor);
    let end = cursor;
    while (end < chars.length && marked.has(end) === isMarked) end++;
    const segment = chars.slice(cursor, end).join('');
    if (isMarked) {
      nodes.push(
        <mark className="siu-cmd-mark" key={cursor}>
          {segment}
        </mark>,
      );
    } else {
      nodes.push(<React.Fragment key={cursor}>{segment}</React.Fragment>);
    }
    cursor = end;
  }
  return <>{nodes}</>;
}

/* -------------------------------------------------------------------------- */
/* Component                                                                  */
/* -------------------------------------------------------------------------- */

export function CommandPalette({
  open,
  onClose,
  bridge,
  onSelectChat,
  onSelectView,
  onOpenPanel,
  onNewProject,
  onOpenSettings,
  onToggleTheme,
}: CommandPaletteProps) {
  const api = bridge ?? (typeof window !== 'undefined' ? window.superiu : undefined);

  const [query, setQuery] = useState('');
  const [bootstrap, setBootstrap] = useState<BootstrapData | null>(null);
  const [loading, setLoading] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [composerOpen, setComposerOpen] = useState(false);
  const [composerTitle, setComposerTitle] = useState('');
  const [composerError, setComposerError] = useState('');
  const [composerSubmitting, setComposerSubmitting] = useState(false);

  const inputRef = useRef<HTMLInputElement>(null);
  const composerInputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  /* Reset transient state whenever the palette opens/closes. */
  useEffect(() => {
    if (!open) {
      setShortcutsOpen(false);
      setComposerOpen(false);
      setComposerTitle('');
      setComposerError('');
      setComposerSubmitting(false);
      return;
    }
    setQuery('');
    setActiveIndex(0);
    setComposerOpen(false);
    setComposerTitle('');
    setComposerError('');
    setComposerSubmitting(false);
  }, [open]);

  /* Fetch bootstrap + subscribe to snapshot/threads pushes while open. */
  useEffect(() => {
    if (!open) return;
    let alive = true;
    let seq = 0;

    const load = async () => {
      if (!api) {
        if (alive) {
          setBootstrap(null);
          setLoading(false);
        }
        return;
      }
      const pending = fetchVisibleBootstrap(api);
      if (!pending) return;
      const req = ++seq;
      try {
        const data = await pending;
        if (alive && req === seq && !isPageHidden()) {
          setBootstrap(data);
          setLoading(false);
        }
      } catch {
        if (alive && req === seq && !isPageHidden()) setLoading(false);
      }
    };

    setLoading(true);
    void load();

    const unsubscribe = api?.onEvent((event) => {
      if (isPageHidden()) return;
      if (event.type === 'snapshot' || event.type === 'threads') {
        void load();
      }
    });
    const unsubLifecycle = subscribePageLifecycle((event) => {
      if (event.type === 'visibility' && event.hidden) {
        seq += 1;
        return;
      }
      if ((event.type === 'visibility' || event.type === 'online') && !event.hidden) {
        void load();
      }
    });

    return () => {
      alive = false;
      unsubscribe?.();
      unsubLifecycle();
    };
  }, [open, api]);

  /* Keep focus inside the palette (search input or inline composer). */
  useEffect(() => {
    if (!open || shortcutsOpen) return;
    const timer = window.setTimeout(() => {
      if (composerOpen) {
        composerInputRef.current?.focus();
      } else {
        inputRef.current?.focus();
      }
    }, 0);
    return () => window.clearTimeout(timer);
  }, [open, composerOpen, shortcutsOpen]);

  const startNewTask = useCallback(() => {
    setComposerOpen(true);
    setComposerTitle('');
    setComposerError('');
  }, []);

  const openShortcuts = useCallback(() => {
    setShortcutsOpen(true);
  }, []);

  const commands = useMemo<CommandDef[]>(() => {
    const runAndClose = (action?: () => void) => () => {
      action?.();
      onClose();
    };
    return [
      {
        id: 'new-task',
        title: '新建需求',
        subtitle: '输入标题并在当前项目创建需求',
        keywords: 'new task create requirement xinjian xuqiu renwu',
        icon: <PlusIcon />,
        run: startNewTask,
      },
      {
        id: 'toggle-theme',
        title: '切换深色/浅色主题',
        subtitle: '在亮色与暗色外观之间切换',
        keywords: 'theme dark light toggle appearance zhuti qiehuan shese qianse',
        icon: <MoonIcon />,
        run: runAndClose(onToggleTheme),
      },
      {
        id: 'open-inbox',
        title: '打开拍板收件箱',
        subtitle: '查看等待你决策的问题与审批',
        keywords: 'inbox decision approval shoujianxiang paiban',
        icon: <InboxIcon />,
        run: runAndClose(() => onSelectView?.('inbox')),
      },
      {
        id: 'open-board',
        title: '打开四列看板',
        subtitle: '按状态查看全部需求任务',
        keywords: 'board kanban four columns kanban sielie',
        icon: <BoardIcon />,
        run: runAndClose(() => onSelectView?.('board')),
      },
      {
        id: 'open-context',
        title: '打开 Context 面板',
        subtitle: '查看项目指令、记忆与上下文文件',
        keywords: 'context panel files memory shangxiawen mianban',
        icon: <ContextIcon />,
        run: runAndClose(() => onOpenPanel?.('context')),
      },
      {
        id: 'open-tasks',
        title: '打开任务面板',
        subtitle: '查看当前项目的任务列表与进度',
        keywords: 'tasks panel todo renwu mianban',
        icon: <TasksIcon />,
        run: runAndClose(() => onOpenPanel?.('tasks')),
      },
      {
        id: 'open-diff',
        title: '打开 Diff 面板',
        subtitle: '查看当前项目的代码差异',
        keywords: 'diff changes git chayi mianban',
        icon: <DiffIcon />,
        run: runAndClose(() => onOpenPanel?.('diff')),
      },
      {
        id: 'new-project',
        title: '新建项目',
        subtitle: '添加一个新的 SuperIU 项目',
        keywords: 'new project create folder xinjian xiangmu',
        icon: <FolderPlusIcon />,
        run: runAndClose(onNewProject),
      },
      {
        id: 'open-settings',
        title: '打开设置',
        subtitle: '调整外观、模型与连接配置',
        keywords: 'settings preferences config shezhi',
        icon: <SettingsIcon />,
        run: runAndClose(onOpenSettings),
      },
      {
        id: 'show-shortcuts',
        title: '查看快捷键',
        subtitle: '打开键盘快捷键速查弹窗',
        keywords: 'shortcuts keyboard help kuaijiejian bangzhu',
        icon: <KeyboardIcon />,
        run: openShortcuts,
      },
    ];
  }, [startNewTask, openShortcuts, onToggleTheme, onSelectView, onOpenPanel, onNewProject, onOpenSettings, onClose]);

  const groups = useMemo<ScoredGroup[]>(() => {
    const q = query.trim();

    const scoreItem = (item: PaletteItem) => {
      const titleMatch = q ? fuzzyMatch(q, item.title) : null;
      const subtitleMatch = q && item.subtitle ? fuzzyMatch(q, item.subtitle) : null;
      const keywordMatch = q && item.keywords ? fuzzyMatch(q, item.keywords) : null;
      const candidates = [titleMatch?.score, subtitleMatch?.score, keywordMatch?.score].filter(
        (score): score is number => typeof score === 'number',
      );
      const score = q ? (candidates.length > 0 ? Math.max(...candidates) : Number.NEGATIVE_INFINITY) : 0;
      if (q && score === Number.NEGATIVE_INFINITY) return null;
      return { item, score, titleMatch, subtitleMatch };
    };

    const filterAndSort = (items: PaletteItem[], emptySort?: (a: PaletteItem, b: PaletteItem) => number) => {
      const scored = items
        .map(scoreItem)
        .filter((entry): entry is NonNullable<typeof entry> => entry !== null);
      if (q) {
        scored.sort((a, b) => b.score - a.score);
      } else if (emptySort) {
        scored.sort((a, b) => emptySort(a.item, b.item));
      }
      return scored;
    };

    const commandItems: PaletteItem[] = commands.map((command) => ({
      key: `command:${command.id}`,
      group: 'commands',
      title: command.title,
      subtitle: command.subtitle,
      keywords: command.keywords,
      icon: command.icon,
      run: command.run,
    }));

    const projects: Project[] = bootstrap?.projects ?? [];
    const projectItems: PaletteItem[] = projects.map((project) => ({
      key: `project:${project.id}`,
      group: 'projects',
      title: project.name,
      subtitle: project.path,
      keywords: `${project.path} ${project.machine ?? ''} ${project.leadAgent ?? ''} project xiangmu`,
      icon: <FolderIcon />,
      meta: project.machine ? <span className="siu-cmd-machine">{project.machine}</span> : undefined,
      run: () => {
        onSelectChat?.(project.id);
        onClose();
      },
    }));

    const projectById = new Map<string, Project>();
    projects.forEach((project) => projectById.set(project.id, project));

    const mainThreadItems: PaletteItem[] = projects.map((project) => {
      const leadStatus = project.leadStatus ?? 'idle';
      const leadAgent = project.leadAgent ?? 'claude';
      return {
        key: `main:${project.id}`,
        group: 'threads',
        title: '主对话',
        subtitle: project.name,
        keywords: `${project.name} ${project.path} main lead 主对话 ${leadAgent}`,
        icon: <span className={`siu-cmd-agent-dot ${agentModifier(leadAgent)}`} />,
        badge: (
          <span className={`siu-cmd-badge siu-cmd-badge--${statusModifier(leadStatus)}`}>
            {statusLabel(leadStatus)}
          </span>
        ),
        run: () => {
          onSelectChat?.(project.id);
          onClose();
        },
      };
    });

    const workerThreads: WorkerThread[] = bootstrap?.threads ?? [];
    const workerItems: PaletteItem[] = workerThreads.map((thread) => {
      const project = projectById.get(thread.projectId);
      const projectName = project?.name ?? thread.projectId;
      return {
        key: `thread:${thread.id}`,
        group: 'threads',
        title: thread.title,
        subtitle: projectName,
        keywords: `${projectName} ${thread.agent} ${thread.model ?? ''} ${thread.branch ?? ''} ${thread.summary ?? ''} ${thread.id}`,
        icon: <span className={`siu-cmd-agent-dot ${agentModifier(thread.agent)}`} />,
        badge: (
          <span className={`siu-cmd-badge siu-cmd-badge--${statusModifier(thread.status)}`}>
            {statusLabel(thread.status)}
          </span>
        ),
        updatedAt: thread.updatedAt,
        run: () => {
          onSelectChat?.(thread.projectId, thread.id);
          onClose();
        },
      };
    });

    const commandScored = filterAndSort(commandItems);
    const projectScored = filterAndSort(projectItems);
    const mainScored = filterAndSort(mainThreadItems);
    const workerScored = filterAndSort(workerItems, (a, b) => {
      const ta = a.updatedAt ? Date.parse(a.updatedAt) : 0;
      const tb = b.updatedAt ? Date.parse(b.updatedAt) : 0;
      return tb - ta;
    }).slice(0, 12);

    const threadScored = q
      ? [...mainScored, ...workerScored].sort((a, b) => b.score - a.score)
      : [...mainScored, ...workerScored];

    const rawGroups = [
      { key: 'commands', label: '操作 Commands', items: commandScored },
      { key: 'projects', label: '项目 Projects', items: projectScored },
      { key: 'threads', label: '会话 Threads', items: threadScored },
    ].filter((group) => group.items.length > 0);

    let index = 0;
    return rawGroups.map((group) => ({
      ...group,
      items: group.items.map((entry) => ({ ...entry, index: index++ })),
    }));
  }, [query, commands, bootstrap, onSelectChat, onClose]);

  const flatItems = useMemo(() => groups.flatMap((group) => group.items), [groups]);
  const activeIndexSafe = flatItems.length > 0 ? Math.min(activeIndex, flatItems.length - 1) : 0;
  const activeItem = flatItems[activeIndexSafe];

  useEffect(() => {
    setActiveIndex(0);
  }, [query, open]);

  useEffect(() => {
    if (flatItems.length === 0) {
      if (activeIndex !== 0) setActiveIndex(0);
    } else if (activeIndex >= flatItems.length) {
      setActiveIndex(flatItems.length - 1);
    }
  }, [flatItems.length, activeIndex]);

  useEffect(() => {
    if (!open || composerOpen) return;
    const container = listRef.current;
    if (!container) return;
    const element = container.querySelector<HTMLElement>(`[data-command-index="${activeIndexSafe}"]`);
    element?.scrollIntoView({ block: 'nearest' });
  }, [activeIndexSafe, open, composerOpen, groups]);

  const targetProject = useMemo(() => {
    if (!bootstrap) return undefined;
    return bootstrap.projects.find((project) => project.id === bootstrap.activeProjectId) ?? bootstrap.projects[0];
  }, [bootstrap]);

  const submitNewTask = useCallback(async () => {
    if (composerSubmitting) return;
    const title = composerTitle.trim();
    if (!title) {
      setComposerError('请输入需求标题');
      composerInputRef.current?.focus();
      return;
    }
    if (!api) {
      setComposerError('未连接服务，无法创建需求');
      return;
    }
    if (!targetProject) {
      setComposerError('没有可用项目，请先新建项目');
      return;
    }

    setComposerSubmitting(true);
    setComposerError('');
    try {
      await api.createTask({ projectId: targetProject.id, title });
      setComposerSubmitting(false);
      onClose();
    } catch (error) {
      setComposerSubmitting(false);
      setComposerError(error instanceof Error ? error.message : '创建失败，请重试');
    }
  }, [api, composerSubmitting, composerTitle, onClose, targetProject]);

  const executeItem = useCallback((item: PaletteItem | undefined) => {
    if (!item) return;
    item.run();
  }, []);

  const handlePanelKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }

    if (composerOpen) {
      if (
        event.key === 'Enter' &&
        !event.nativeEvent.isComposing &&
        event.target === composerInputRef.current
      ) {
        event.preventDefault();
        void submitNewTask();
        return;
      }
      if (event.key === 'Tab') {
        const focusable = Array.from(
          panelRef.current?.querySelectorAll<HTMLElement>('input, button:not([disabled])') ?? [],
        );
        if (focusable.length > 0) {
          event.preventDefault();
          const current = focusable.indexOf(document.activeElement as HTMLElement);
          const delta = event.shiftKey ? -1 : 1;
          const next = current < 0 ? 0 : (current + delta + focusable.length) % focusable.length;
          focusable[next]?.focus();
        }
      }
      return;
    }

    if (event.key === 'ArrowDown') {
      event.preventDefault();
      if (flatItems.length > 0) setActiveIndex((index) => (index + 1) % flatItems.length);
      return;
    }

    if (event.key === 'ArrowUp') {
      event.preventDefault();
      if (flatItems.length > 0) {
        setActiveIndex((index) => (index - 1 + flatItems.length) % flatItems.length);
      }
      return;
    }

    if (event.key === 'Tab') {
      event.preventDefault();
      if (document.activeElement === inputRef.current) {
        listRef.current?.focus();
      } else {
        inputRef.current?.focus();
      }
      return;
    }

    if (event.key === 'Enter') {
      if (event.nativeEvent.isComposing) return;
      event.preventDefault();
      executeItem(activeItem?.item);
    }
  };

  if (!open) return null;

  if (shortcutsOpen) {
    return (
      <ShortcutsModal
        open
        onClose={() => {
          setShortcutsOpen(false);
          onClose();
        }}
      />
    );
  }

  const handleBackdropMouseDown = (event: React.MouseEvent<HTMLDivElement>) => {
    if (event.target === event.currentTarget) onClose();
  };

  return (
    <div className="siu-cmd-overlay" role="presentation" onMouseDown={handleBackdropMouseDown}>
      <div
        ref={panelRef}
        className="siu-cmd-panel"
        role="dialog"
        aria-modal="true"
        aria-label="命令面板"
        onKeyDown={handlePanelKeyDown}
      >
        {composerOpen ? (
          <div className="siu-cmd-composer">
            <div className="siu-cmd-composer-row">
              <span className="siu-cmd-composer-icon">
                <PlusIcon />
              </span>
              <input
                ref={composerInputRef}
                className="siu-cmd-composer-input"
                value={composerTitle}
                onChange={(event) => {
                  setComposerTitle(event.target.value);
                  if (composerError) setComposerError('');
                }}
                placeholder="输入需求标题，回车创建…"
                aria-label="需求标题"
                disabled={composerSubmitting}
                autoComplete="off"
              />
              <button
                type="button"
                className="siu-cmd-btn siu-cmd-btn--primary"
                onClick={() => void submitNewTask()}
                disabled={composerSubmitting}
              >
                {composerSubmitting ? '创建中…' : '创建需求'}
              </button>
              <button
                type="button"
                className="siu-cmd-btn siu-cmd-btn--ghost"
                onClick={() => {
                  setComposerOpen(false);
                  setComposerTitle('');
                  setComposerError('');
                  inputRef.current?.focus();
                }}
                disabled={composerSubmitting}
              >
                取消创建
              </button>
            </div>
            <div className="siu-cmd-composer-hint">
              <span>将创建在「{targetProject?.name ?? '未选择项目'}」</span>
              {composerError ? (
                <span className="siu-cmd-composer-error">{composerError}</span>
              ) : (
                <span>Enter 创建 · Esc 关闭</span>
              )}
            </div>
          </div>
        ) : (
          <div className="siu-cmd-search">
            <span className="siu-cmd-search-icon">
              <SearchIcon />
            </span>
            <input
              ref={inputRef}
              className="siu-cmd-input"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="搜索项目、会话，或输入命令…"
              role="combobox"
              aria-expanded="true"
              aria-autocomplete="list"
              aria-controls="siu-cmd-listbox"
              aria-activedescendant={activeItem ? `siu-cmd-option-${activeItem.index}` : undefined}
              spellCheck={false}
              autoComplete="off"
            />
            {loading ? (
              <span className="siu-cmd-search-status">加载中…</span>
            ) : (
              <kbd className="siu-kbd siu-cmd-search-hint">Esc</kbd>
            )}
          </div>
        )}

        {composerOpen ? (
          <div className="siu-cmd-composer-body">
            <div className="siu-cmd-composer-tip">
              为当前项目创建一条新需求，创建后会出现在任务面板与四列看板中。
            </div>
          </div>
        ) : (
          <div
            ref={listRef}
            id="siu-cmd-listbox"
            className="siu-cmd-list"
            role="listbox"
            tabIndex={-1}
            aria-label="命令与搜索结果"
          >
            {groups.length === 0 ? (
              <div className="siu-cmd-empty">
                <span className="siu-cmd-empty-icon">
                  <SearchIcon />
                </span>
                <div className="siu-cmd-empty-title">未找到匹配项</div>
                <div className="siu-cmd-empty-hint">试试搜索项目名、会话标题或命令</div>
              </div>
            ) : (
              groups.map((group) => (
                <div className="siu-cmd-group" key={group.key} role="group" aria-label={group.label}>
                  <div className="siu-cmd-group-label">{group.label}</div>
                  {group.items.map(({ item, index, titleMatch, subtitleMatch }) => (
                    <div
                      key={item.key}
                      id={`siu-cmd-option-${index}`}
                      data-command-index={index}
                      data-active={index === activeIndexSafe}
                      className="siu-cmd-item"
                      role="option"
                      aria-selected={index === activeIndexSafe}
                      onMouseMove={() => setActiveIndex(index)}
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => executeItem(item)}
                    >
                      <span className="siu-cmd-item-icon">{item.icon}</span>
                      <span className="siu-cmd-item-main">
                        <span className="siu-cmd-item-title">
                          <Highlight text={item.title} indices={titleMatch?.indices} />
                        </span>
                        {item.subtitle ? (
                          <span className="siu-cmd-item-subtitle">
                            <Highlight text={item.subtitle} indices={subtitleMatch?.indices} />
                          </span>
                        ) : null}
                      </span>
                      {item.meta ? <span className="siu-cmd-item-meta">{item.meta}</span> : null}
                      {item.badge ? <span className="siu-cmd-item-meta">{item.badge}</span> : null}
                    </div>
                  ))}
                </div>
              ))
            )}
          </div>
        )}

        <div className="siu-cmd-footer">
          <div className="siu-cmd-footer-hints">
            {composerOpen ? (
              <>
                <span className="siu-cmd-footer-hint">
                  <kbd className="siu-kbd">↵</kbd> 创建
                </span>
                <span className="siu-cmd-footer-hint">
                  <kbd className="siu-kbd">esc</kbd> 关闭
                </span>
              </>
            ) : (
              <>
                <span className="siu-cmd-footer-hint">
                  <kbd className="siu-kbd">↑↓</kbd> 选择
                </span>
                <span className="siu-cmd-footer-hint">
                  <kbd className="siu-kbd">↵</kbd> 打开
                </span>
                <span className="siu-cmd-footer-hint">
                  <kbd className="siu-kbd">esc</kbd> 关闭
                </span>
              </>
            )}
          </div>
          <span className="siu-cmd-footer-brand">SuperIU Command</span>
        </div>
      </div>
    </div>
  );
}

export default CommandPalette;
