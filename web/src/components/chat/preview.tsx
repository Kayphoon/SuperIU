import * as React from 'react';
import { createRoot } from 'react-dom/client';
import type {
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ContextData,
  DiffFile,
  FeatureTask,
  GitStatus,
  InboxItem,
  MemoryNote,
  ModelOption,
  Project,
  PushEvent,
  SendMessageParams,
  TaskStatus,
  ToolPart,
  WorkerDetail,
  WorkerThread,
} from '../../api/types';
import { ChatView } from './ChatView';

/* ------------------------------------------------------------------ */
/* Fixtures                                                            */
/* ------------------------------------------------------------------ */

const PROJECT_ID = 'superiu';

const MODELS: ModelOption[] = [
  { id: 'claude-sonnet-4-5', label: 'Claude Sonnet 4.5', group: 'Anthropic' },
  { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
  { id: 'claude-haiku-4-5', label: 'Claude Haiku 4.5', group: 'Anthropic' },
  { id: 'gpt-5-codex', label: 'GPT-5 Codex', group: 'OpenAI' },
  { id: 'gpt-5', label: 'GPT-5', group: 'OpenAI' },
  { id: 'o4-mini', label: 'o4-mini', group: 'OpenAI' },
  { id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro', group: 'Google' },
  { id: 'gemini-2.5-flash', label: 'Gemini 2.5 Flash', group: 'Google' },
  { id: 'pi-auto', label: 'Pi Auto', group: 'Pi' },
];

function isoMinutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

function isoYesterday(hour: number, minute: number): string {
  const d = new Date();
  d.setDate(d.getDate() - 1);
  d.setHours(hour, minute, 0, 0);
  return d.toISOString();
}

const WORKERS: WorkerThread[] = [
  {
    id: 'w1',
    projectId: PROJECT_ID,
    batch: 'batch-1',
    taskId: 'task-1',
    title: 'Composer 模型选择器',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    status: 'working',
    gtd: 'in_progress',
    summary: '实现分组模型下拉、搜索与键盘导航',
    stepDone: 2,
    stepTotal: 4,
    lastNote: 'Writing ModelSelect.tsx',
    worktree: '/root/xkfnb/superiu-worktrees/webui-chat',
    branch: 'feat/webui-chat',
    contextPercent: 41,
    costUsd: 0.018,
    updatedAt: isoMinutesAgo(2),
    unread: true,
  },
  {
    id: 'w2',
    projectId: PROJECT_ID,
    batch: 'batch-1',
    taskId: 'task-2',
    title: 'Markdown 渲染器',
    agent: 'codex',
    model: 'gpt-5-codex',
    status: 'done',
    gtd: 'done',
    summary: '手写安全 Markdown 渲染',
    stepDone: 5,
    stepTotal: 5,
    lastNote: 'Hand-written renderer ready',
    contextPercent: 38,
    costUsd: 0.012,
    updatedAt: isoMinutesAgo(18),
  },
  {
    id: 'w3',
    projectId: PROJECT_ID,
    batch: 'batch-1',
    taskId: 'task-3',
    title: '工具卡与进度卡',
    agent: 'agy',
    model: 'gemini-2.5-pro',
    status: 'needs_input',
    gtd: 'inbox',
    summary: '对齐 Alma 折叠行与 hover 预览',
    stepDone: 1,
    stepTotal: 3,
    lastNote: '等待确认 popover 交互',
    contextPercent: 33,
    costUsd: 0.009,
    updatedAt: isoMinutesAgo(9),
    unread: true,
  },
  {
    id: 'w4',
    projectId: PROJECT_ID,
    batch: 'batch-1',
    taskId: 'task-4',
    title: '预览页与 MockBridge',
    agent: 'pi',
    model: 'pi-auto',
    status: 'working',
    gtd: 'in_progress',
    summary: 'MockBridge 覆盖 ApiBridge 全部 20 个方法',
    stepDone: 1,
    stepTotal: 2,
    lastNote: 'Running esbuild bundle',
    contextPercent: 22,
    costUsd: 0.004,
    updatedAt: isoMinutesAgo(4),
  },
  {
    id: 'w5',
    projectId: PROJECT_ID,
    title: '文档整理',
    agent: 'claude',
    model: 'claude-haiku-4-5',
    status: 'idle',
    gtd: 'inbox',
    summary: '补充组件 props 说明',
    updatedAt: isoMinutesAgo(120),
  },
];

const TASKS: FeatureTask[] = [
  {
    id: 'task-1',
    projectId: PROJECT_ID,
    title: '主对话区组件',
    status: 'running',
    description: '高保真复刻 Alma 主对话界面',
    threadIds: ['w1', 'w2', 'w3', 'w4'],
    stepDone: 9,
    stepTotal: 13,
    updatedAt: isoMinutesAgo(2),
  },
  {
    id: 'task-2',
    projectId: PROJECT_ID,
    title: 'Markdown 渲染',
    status: 'done',
    threadIds: ['w2'],
    stepDone: 5,
    stepTotal: 5,
    updatedAt: isoMinutesAgo(18),
  },
  {
    id: 'task-3',
    projectId: PROJECT_ID,
    title: '交互细节确认',
    status: 'review',
    threadIds: ['w3'],
    stepDone: 1,
    stepTotal: 3,
    updatedAt: isoMinutesAgo(9),
  },
];

const INBOX: InboxItem[] = [
  {
    id: 'inbox-1',
    projectId: PROJECT_ID,
    threadId: 'w3',
    threadTitle: '工具卡与进度卡',
    kind: 'question',
    title: '窄屏下进度卡 popover 如何定位？',
    detail: '当前是左对齐 + max-width 限制，避免溢出容器。',
    options: ['左对齐即可', '改为底部抽屉'],
    createdAt: isoMinutesAgo(9),
  },
];

const DIFF_FILES: DiffFile[] = [
  {
    path: 'web/src/styles/tokens.css',
    status: 'A',
    additions: 154,
    deletions: 0,
    diff: '@@ -0,0 +1,154 @@\n+:root {\n+  --background: #fcfcfc;\n+  --foreground: #18181b;\n+}',
  },
  {
    path: 'web/src/components/chat/ChatView.tsx',
    status: 'A',
    additions: 388,
    deletions: 0,
    diff: '@@ -0,0 +1,388 @@\n+export function ChatView(props: ChatViewProps) { ... }',
  },
];

const GIT_STATUS: GitStatus = {
  branch: 'feat/webui-chat',
  ahead: 0,
  behind: 0,
  files: DIFF_FILES,
};

const PROJECT: Project = {
  id: PROJECT_ID,
  name: 'SuperIU WebUI',
  path: '/root/xkfnb/superiu-worktrees/webui-chat',
  machine: '本机',
  leadAgent: 'claude',
  leadModel: 'claude-sonnet-4-5',
  leadStatus: 'idle',
};

function tool(part: ToolPart): { type: 'tool'; tool: ToolPart } {
  return { type: 'tool', tool: part };
}

const LONG_BASH_OUTPUT = [
  '/tmp/chat-preview.js      184.2kb',
  '/tmp/chat-preview.css      21.6kb',
  '',
  'Done in 62ms',
  '',
  '> npx tsc --noEmit --strict ...',
  '✓ 0 errors',
  '',
  'src/components/chat/AgentIcon.tsx',
  'src/components/chat/ChatView.css',
  'src/components/chat/ChatView.tsx',
  'src/components/chat/Composer.tsx',
  'src/components/chat/EmptyState.tsx',
  'src/components/chat/Markdown.tsx',
  'src/components/chat/MessageBubble.tsx',
  'src/components/chat/MessageList.tsx',
  'src/components/chat/ProgressCard.tsx',
  'src/components/chat/ThinkingBlock.tsx',
  'src/components/chat/ToolCard.tsx',
  'src/components/chat/WorkingStrip.tsx',
  'src/components/chat/index.ts',
  'src/components/chat/preview.tsx',
  'web/preview-chat.html',
  'web/src/styles/tokens.css',
].join('\n');

const PROGRESS_ITEMS_RUNNING = [
  {
    threadId: 'w1',
    title: 'Composer 模型选择器',
    agent: 'claude',
    status: 'working' as const,
    stepDone: 2,
    stepTotal: 4,
    currentLine: 'Writing ModelSelect.tsx',
  },
  {
    threadId: 'w2',
    title: 'Markdown 渲染器',
    agent: 'codex',
    status: 'done' as const,
    stepDone: 5,
    stepTotal: 5,
  },
  {
    threadId: 'w3',
    title: '工具卡与进度卡',
    agent: 'agy',
    status: 'needs_input' as const,
    stepDone: 1,
    stepTotal: 3,
    currentLine: '等待确认 popover 交互',
  },
  {
    threadId: 'w4',
    title: '预览页与 MockBridge',
    agent: 'pi',
    status: 'working' as const,
    stepDone: 1,
    stepTotal: 2,
    currentLine: 'Running esbuild bundle',
  },
];

const PROGRESS_ITEMS_DONE = PROGRESS_ITEMS_RUNNING.map((item) => ({
  ...item,
  status: 'done' as const,
  stepDone: item.stepTotal,
}));

const SAMPLE_MESSAGES: ChatMessage[] = [
  {
    id: 'm01',
    role: 'user',
    createdAt: isoYesterday(16, 18),
    parts: [{ type: 'text', text: '帮我梳理一下 SuperIU WebUI 的现状，重点看主对话区还有哪些没做。' }],
  },
  {
    id: 'm02',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoYesterday(16, 19),
    parts: [
      {
        type: 'thinking',
        text: '用户想了解 WebUI 主对话区的现状。先回忆现有 web/src 结构和 API 契约，再列出缺口，避免泛泛而谈。',
        durationMs: 2400,
      },
      {
        type: 'text',
        text: [
          '## 现状概览',
          '',
          '目前仓库里只有 `web/src/api/types.ts`，前端组件层还是空白。主对话区需要从零搭起：',
          '',
          '- **消息渲染**：Markdown、思考块、工具卡、进度卡、汇报卡',
          '- **输入区**：Composer + 模型选择 + 草稿缓存',
          '- **实时性**：`bridge.onEvent` 增量更新与静默刷新',
          '- **空态与滚动**：首次输入引导、回到底部浮钮',
          '',
          '> 目标是对齐 Alma 桌面端的克制风格：细分割线、柔和灰阶、紧凑信息密度。',
        ].join('\n'),
      },
    ],
    usage: { input: 1840, output: 512, cacheRead: 10240 },
    contextPercent: 9,
    costUsd: 0.0084,
  },
  {
    id: 'm03',
    role: 'user',
    createdAt: isoYesterday(16, 22),
    parts: [{ type: 'text', text: '先把 API 契约对齐一下，列出关键类型。' }],
  },
  {
    id: 'm04',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoYesterday(16, 23),
    parts: [
      {
        type: 'text',
        text: [
          '契约都集中在 `ApiBridge` 与 `ContentPart` 上，核心结构如下：',
          '',
          '| 类型 | 作用 | 关键字段 |',
          '| --- | --- | --- |',
          '| `ChatMessage` | 一条对话消息 | `role`、`parts`、`usage`、`contextPercent` |',
          '| `ContentPart` | 扁平联合内容块 | `text` / `thinking` / `tool` / `progress_card` / `report` |',
          '| `ToolPart` | 工具调用 | `name`、`status`、`input`、`result` |',
          '| `ProgressCardPart` | 批量线程进度 | `batchId`、`doneCount`、`totalCount`、`items` |',
          '| `ReportPart` | 子线程自动汇报 | `threadId`、`status`、`summary` |',
          '',
          '示例：',
          '',
          '```ts',
          "type ContentPart =",
          "  | { type: 'text'; text: string }",
          "  | { type: 'thinking'; text: string; durationMs?: number }",
          "  | { type: 'tool'; tool: ToolPart }",
          "  | { type: 'progress_card'; batchId: string; doneCount: number; totalCount: number; items: ProgressCardItem[] }",
          "  | { type: 'report'; threadId: string; threadTitle: string; status: 'done' | 'needs_you' | 'failed'; summary: string };",
          '```',
        ].join('\n'),
      },
    ],
    usage: { input: 3120, output: 780, cacheRead: 15360 },
    contextPercent: 16,
    costUsd: 0.0142,
  },
  {
    id: 'm05',
    role: 'user',
    createdAt: isoYesterday(16, 27),
    parts: [{ type: 'text', text: '检查一下现有实现和契约的差距。' }],
  },
  {
    id: 'm06',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoYesterday(16, 28),
    parts: [
      {
        type: 'thinking',
        text: '用 Read 看一下 types.ts，再用 Grep 搜一下 web/src 下有没有现成的 tsx 组件。',
        durationMs: 1600,
      },
      tool({
        id: 't1',
        name: 'Read',
        summary: 'web/src/api/types.ts',
        filePath: 'web/src/api/types.ts',
        input: { file_path: 'web/src/api/types.ts' },
        result:
          '// Shared frontend-backend contract for SuperIU WebUI (Alma-style UI on Mygo WebUI).\n\nexport type AgentKind = \'claude\' | \'codex\' | \'agy\' | \'pi\' | string;\nexport interface ChatMessage { id: string; role: \'user\' | \'assistant\' | \'system\'; ... }',
        status: 'done',
        durationMs: 42,
      }),
      tool({
        id: 't2',
        name: 'Grep',
        summary: 'web/src/**/*.tsx',
        input: { pattern: 'export function', path: 'web/src' },
        result: 'No files found',
        status: 'done',
        durationMs: 18,
      }),
      {
        type: 'text',
        text: [
          '差距很明确：',
          '',
          '1. 只有 `types.ts`，没有任何组件文件',
          '2. 缺少设计 token（亮/暗主题变量与滚动条样式）',
          '3. 缺少独立预览页与 `MockBridge` 验证数据',
          '',
          '建议按 `tokens.css` → 基础组件 → `ChatView` → 预览页的顺序推进。',
        ].join('\n'),
      },
    ],
    usage: { input: 2210, output: 468, cacheRead: 10240 },
    contextPercent: 21,
    costUsd: 0.0061,
  },
  {
    id: 'm07',
    role: 'user',
    createdAt: isoMinutesAgo(95),
    parts: [{ type: 'text', text: '给 composer 加模型选择，支持分组、搜索和键盘导航。' }],
  },
  {
    id: 'm08',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(94),
    parts: [
      {
        type: 'text',
        text: '先把模型选择器拆成 `ModelSelect`，从 `bridge.getBootstrap().models` 拉取列表，空列表时用默认常用模型兜底。',
      },
      tool({
        id: 't3',
        name: 'Edit',
        summary: 'Composer.tsx',
        filePath: 'web/src/components/chat/Composer.tsx',
        additions: 128,
        deletions: 6,
        input: {
          file_path: 'web/src/components/chat/Composer.tsx',
          old_string: 'export function Composer(...)',
          new_string: 'export function ModelSelect(...) { ... }\nexport function Composer(...) { ... }',
        },
        result: 'Applied 1 edit to Composer.tsx',
        status: 'done',
        durationMs: 120,
      }),
      {
        type: 'text',
        text: '支持按 `group` 分组显示、顶部搜索过滤，以及 ↑/↓/Enter/Esc 键盘操作。',
      },
    ],
    usage: { input: 4210, output: 1240, cacheRead: 20480 },
    contextPercent: 28,
    costUsd: 0.0195,
  },
  {
    id: 'm09',
    role: 'user',
    createdAt: isoMinutesAgo(82),
    parts: [{ type: 'text', text: '顺便把工具卡和进度卡也做了，风格对齐 Alma。' }],
  },
  {
    id: 'm10',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(81),
    parts: [
      {
        type: 'thinking',
        text: '工具卡需要折叠行 + 展开输入输出；进度卡需要同批线程聚合、hover 预览与点击跳转。样式保持细边框与克制灰阶。',
        durationMs: 3600,
      },
      tool({
        id: 't4',
        name: 'Bash',
        summary: 'ls web/src/components/chat',
        input: { command: 'ls web/src/components/chat' },
        result:
          'AgentIcon.tsx\nChatView.css\nChatView.tsx\nComposer.tsx\nEmptyState.tsx\nMarkdown.tsx\nMessageBubble.tsx\nMessageList.tsx\nProgressCard.tsx\nThinkingBlock.tsx\nToolCard.tsx\nWorkingStrip.tsx',
        status: 'done',
        durationMs: 35,
      }),
      tool({
        id: 't5',
        name: 'Edit',
        summary: 'ToolCard.tsx',
        filePath: 'web/src/components/chat/ToolCard.tsx',
        additions: 96,
        deletions: 0,
        input: {
          file_path: 'web/src/components/chat/ToolCard.tsx',
          new_string: 'export function ToolCard({ tool }: ToolCardProps) { ... }',
        },
        result: 'Created ToolCard.tsx',
        status: 'done',
        durationMs: 88,
      }),
      tool({
        id: 't6',
        name: 'Bash',
        summary: 'npx tsc --noEmit',
        input: { command: 'npx tsc --noEmit' },
        result:
          "src/components/chat/Markdown.tsx(112,18): error TS2322: Type 'Token' is not assignable to type 'never'.\nsrc/components/chat/Markdown.tsx(148,7): error TS2345: Argument of type 'string' is not assignable to parameter of type 'never'.",
        status: 'error',
        durationMs: 2400,
      }),
      {
        type: 'text',
        text: '`tsc` 报了两个类型错误，原因是 token 数组的联合推断过窄。把 `tokenizeLine` 的返回类型显式标注为 `Token[]` 后重新验证。',
      },
      tool({
        id: 't7',
        name: 'Edit',
        summary: 'Markdown.tsx',
        filePath: 'web/src/components/chat/Markdown.tsx',
        additions: 2,
        deletions: 2,
        input: {
          file_path: 'web/src/components/chat/Markdown.tsx',
          old_string: 'function tokenizeLine(line: string, lang: string) {',
          new_string: 'function tokenizeLine(line: string, lang: string): Token[] {',
        },
        result: 'Applied 1 edit to Markdown.tsx',
        status: 'done',
        durationMs: 64,
      }),
    ],
    usage: { input: 6840, output: 1860, cacheRead: 31200 },
    contextPercent: 37,
    costUsd: 0.0281,
  },
  {
    id: 'm11',
    role: 'user',
    createdAt: isoMinutesAgo(68),
    parts: [{ type: 'text', text: '现在跑一下验证。' }],
  },
  {
    id: 'm12',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(67),
    parts: [
      tool({
        id: 't8',
        name: 'Bash',
        summary: 'npx esbuild … && npx tsc --noEmit',
        input: {
          command:
            'npx --yes esbuild web/src/components/chat/preview.tsx --bundle --outfile=/tmp/chat-preview.js --loader:.css=css && npx tsc --noEmit',
        },
        result: LONG_BASH_OUTPUT,
        status: 'done',
        durationMs: 5120,
      }),
      {
        type: 'text',
        text: '验证通过：esbuild 打包无错误，`tsc` 零类型错误。',
      },
    ],
    usage: { input: 3120, output: 340, cacheRead: 28000 },
    contextPercent: 44,
    costUsd: 0.0114,
  },
  {
    id: 'm13',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(55),
    parts: [
      {
        type: 'progress_card',
        batchId: 'batch-1',
        summary: '4 threads',
        doneCount: 1,
        totalCount: 4,
        items: PROGRESS_ITEMS_RUNNING,
      },
      {
        type: 'text',
        text: '并行分派了 4 个子线程推进剩余细节，其中 `Composer 模型选择器` 和 `预览页与 MockBridge` 还在进行中。',
      },
    ],
    usage: { input: 4120, output: 520, cacheRead: 32000 },
    contextPercent: 52,
    costUsd: 0.0135,
  },
  {
    id: 'm14',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(40),
    parts: [
      {
        type: 'report',
        threadId: 'w2',
        threadTitle: 'Markdown 渲染器',
        taskId: 'task-2',
        summary: '完成手写 Markdown 渲染：代码块高亮、表格、任务列表、引用与安全链接，无第三方依赖。',
        status: 'done',
      },
      {
        type: 'report',
        threadId: 'w3',
        threadTitle: '工具卡与进度卡',
        taskId: 'task-3',
        summary: '进度卡折叠行与 hover 预览已完成，需要确认窄屏下 popover 的定位策略。',
        status: 'needs_you',
      },
    ],
    usage: { input: 1240, output: 310, cacheRead: 38400 },
    contextPercent: 58,
    costUsd: 0.0072,
  },
  {
    id: 'm15',
    role: 'user',
    createdAt: isoMinutesAgo(30),
    parts: [{ type: 'text', text: '进度卡的 popover 在窄屏用左对齐就行，别溢出容器。' }],
  },
  {
    id: 'm16',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(29),
    parts: [
      tool({
        id: 't9',
        name: 'Read',
        summary: 'ProgressCard.tsx',
        filePath: 'web/src/components/chat/ProgressCard.tsx',
        input: { file_path: 'web/src/components/chat/ProgressCard.tsx' },
        result: 'export function ProgressCard({ part, onOpenThread, defaultOpen }: ProgressCardProps) { ... }',
        status: 'done',
        durationMs: 31,
      }),
      tool({
        id: 't10',
        name: 'Bash',
        summary: 'git diff --stat',
        input: { command: 'git diff --stat' },
        result: '',
        status: 'pending_approval',
      }),
      {
        type: 'text',
        text: '已按左对齐处理，并给 popover 加了 `max-width: min(360px, 90vw)`。下面这条命令等待你确认后执行。',
      },
    ],
    usage: { input: 2240, output: 420, cacheRead: 42000 },
    contextPercent: 63,
    costUsd: 0.0098,
  },
  {
    id: 'm17',
    role: 'user',
    createdAt: isoMinutesAgo(20),
    parts: [{ type: 'text', text: '确认执行，然后收个尾。' }],
  },
  {
    id: 'm18',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(19),
    parts: [
      tool({
        id: 't11',
        name: 'Bash',
        summary: 'git status --short',
        input: { command: 'git status --short' },
        result:
          '?? web/preview-chat.html\n?? web/src/components/chat/\n?? web/src/styles/tokens.css',
        status: 'done',
        durationMs: 22,
      }),
      {
        type: 'text',
        text: '工作树只包含新增的前端文件，没有改动 `web/src/api/types.ts`。',
      },
    ],
    usage: { input: 1680, output: 220, cacheRead: 45000 },
    contextPercent: 67,
    costUsd: 0.0063,
  },
  {
    id: 'm19',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(12),
    parts: [
      {
        type: 'progress_card',
        batchId: 'batch-2',
        summary: '4 threads',
        doneCount: 4,
        totalCount: 4,
        items: PROGRESS_ITEMS_DONE,
      },
      {
        type: 'text',
        text: '4 个子线程全部完成，进度卡展开后可以点击任意一行跳转到对应线程。',
      },
    ],
    usage: { input: 1820, output: 360, cacheRead: 47000 },
    contextPercent: 71,
    costUsd: 0.0071,
  },
  {
    id: 'm20',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(8),
    parts: [
      {
        type: 'report',
        threadId: 'w1',
        threadTitle: 'Composer 模型选择器',
        taskId: 'task-1',
        summary: 'ModelSelect 已支持分组、搜索、键盘导航与默认模型兜底。',
        status: 'done',
      },
      {
        type: 'report',
        threadId: 'w4',
        threadTitle: '预览页与 MockBridge',
        taskId: 'task-1',
        summary: 'MockBridge 已实现 ApiBridge 全部 20 个方法，预览页支持 theme/empty/worker 参数。',
        status: 'done',
      },
    ],
    usage: { input: 1420, output: 280, cacheRead: 49200 },
    contextPercent: 74,
    costUsd: 0.0068,
  },
  {
    id: 'm21',
    role: 'user',
    createdAt: isoMinutesAgo(4),
    parts: [{ type: 'text', text: '最后把深色主题和空态也看一眼。' }],
  },
  {
    id: 'm22',
    role: 'assistant',
    authorLabel: 'SuperIU',
    agent: 'claude',
    model: 'claude-sonnet-4-5',
    createdAt: isoMinutesAgo(2),
    parts: [
      {
        type: 'thinking',
        text: '检查暗色下的分割线对比度、代码块底色和 popover 阴影。空态需要保持居中且 4 张卡片在窄屏折成单列。',
        durationMs: 1800,
      },
      {
        type: 'text',
        text: [
          '深色主题使用 `#111113` / `#18181b`，避免纯黑刺眼；分割线与代码块底色都通过 token 切换。空态在窄屏下自动变成单列。',
          '',
          '- [x] 深色主题 token 完整',
          '- [x] 空态建议卡片可点击填入 composer',
          '- [ ] 等待你确认最终视觉细节',
          '',
          '最终可以打开 `preview-chat.html` 切换 `?theme=dark` 与 `?empty=1` 查看效果。',
        ].join('\n'),
      },
    ],
    usage: { input: 5240, output: 920, cacheRead: 48120 },
    contextPercent: 78,
    costUsd: 0.041,
  },
];

/* ------------------------------------------------------------------ */
/* MockBridge                                                          */
/* ------------------------------------------------------------------ */

class MockBridge implements ApiBridge {
  private listeners = new Set<(ev: PushEvent) => void>();
  private messages: ChatMessage[];
  private timers: number[] = [];
  private seq = 100;

  constructor(opts: { empty?: boolean } = {}) {
    this.messages = opts.empty ? [] : SAMPLE_MESSAGES.map((m) => ({ ...m }));
  }

  private emit(ev: PushEvent): void {
    this.listeners.forEach((h) => {
      try {
        h(ev);
      } catch (e) {
        console.error('[MockBridge] listener error', e);
      }
    });
  }

  private emitMessages(): void {
    this.emit({
      type: 'messages',
      projectId: PROJECT_ID,
      messages: this.messages.map((m) => ({ ...m })),
    });
  }

  private clearTimers(): void {
    this.timers.forEach((t) => window.clearTimeout(t));
    this.timers = [];
  }

  async getBootstrap(): Promise<BootstrapData> {
    return {
      projects: [PROJECT],
      activeProjectId: PROJECT_ID,
      threads: WORKERS.map((w) => ({ ...w })),
      tasks: TASKS.map((t) => ({ ...t })),
      inbox: INBOX.map((i) => ({ ...i })),
      models: MODELS.map((m) => ({ ...m })),
      connection: { ok: true, label: 'Preview Mock', serverName: 'mock-bridge' },
    };
  }

  async getMessages(params: { projectId: string; threadId?: string; before?: string; limit?: number }) {
    void params;
    return {
      messages: this.messages.map((m) => ({ ...m })),
      hasMore: false,
      title: 'WebUI 对话界面复刻',
    };
  }

  async getWorkerDetail(params: { threadId: string }): Promise<WorkerDetail> {
    const thread = WORKERS.find((w) => w.id === params.threadId) ?? WORKERS[0];
    return {
      thread: { ...thread },
      messages: [],
      git: GIT_STATUS,
      todos: [
        { text: '对齐类型契约', done: true },
        { text: '实现组件与样式', done: true },
        { text: '等待验收', done: false },
      ],
    };
  }

  async getTaskDetail(params: { taskId: string }) {
    const task = TASKS.find((t) => t.id === params.taskId) ?? TASKS[0];
    return {
      task: { ...task },
      threads: WORKERS.map((w) => ({ ...w })),
      diff: DIFF_FILES.map((f) => ({ ...f })),
    };
  }

  async getContext(params: { projectId: string }): Promise<ContextData> {
    return {
      projectId: params.projectId,
      instructions: '只做前端 React + TypeScript + 纯 CSS 组件，不修改 web/src/api/types.ts。',
      notes: [
        {
          id: 'note-1',
          text: '视觉对齐 Alma 桌面端：细分割线、柔和灰阶、紧凑信息密度。',
          source: 'user',
          pinned: true,
          rev: 1,
          updatedAt: isoMinutesAgo(30),
        },
      ],
      files: [
        { path: 'web/src/api/types.ts', pinned: true, addedBy: 'user', size: 7216 },
        { path: 'AGENTS.md', pinned: false, addedBy: 'SuperIU', size: 981 },
      ],
    };
  }

  async getProjectDiff(params: { projectId: string }): Promise<GitStatus> {
    void params;
    return GIT_STATUS;
  }

  async sendMessage(params: SendMessageParams): Promise<{ ok: boolean; message?: ChatMessage }> {
    const text = params.text.trim();
    const userMessage: ChatMessage = {
      id: `mock-u-${++this.seq}`,
      role: 'user',
      authorLabel: 'You',
      createdAt: new Date().toISOString(),
      parts: [{ type: 'text', text }],
    };
    this.messages = [...this.messages, userMessage];
    this.emitMessages();

    const assistantId = `mock-a-${++this.seq}`;
    const t1 = window.setTimeout(() => {
      const draft: ChatMessage = {
        id: assistantId,
        role: 'assistant',
        authorLabel: 'SuperIU',
        agent: 'claude',
        model: params.model || 'claude-sonnet-4-5',
        createdAt: new Date().toISOString(),
        streaming: true,
        parts: [{ type: 'text', text: `收到：**${text}**\n\n这是预览环境的 Mock 回复，正在生成…` }],
      };
      this.messages = [...this.messages, draft];
      this.emitMessages();

      const t2 = window.setTimeout(() => {
        this.messages = this.messages.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                streaming: false,
                parts: [
                  {
                    type: 'text',
                    text: [
                      `收到：**${text}**`,
                      '',
                      '这是预览环境里的 Mock 回复，用来演示：',
                      '',
                      '- 乐观插入用户消息',
                      '- 流式状态与停止按钮（`bridge.interrupt`）',
                      '- 模型选择器与草稿缓存',
                      '',
                      '```ts',
                      "await bridge.sendMessage({ projectId, text, model });",
                      '```',
                    ].join('\n'),
                  },
                ],
                usage: { input: 1240, output: 268, cacheRead: 18400 },
                contextPercent: 79,
                costUsd: 0.0064,
              }
            : m,
        );
        this.emitMessages();
      }, 1200);
      this.timers.push(t2);
    }, 450);
    this.timers.push(t1);

    return { ok: true, message: userMessage };
  }

  async interrupt(params: { threadId?: string; projectId: string }): Promise<{ ok: boolean }> {
    void params;
    this.clearTimers();
    this.messages = this.messages.map((m) => (m.streaming ? { ...m, streaming: false } : m));
    this.emitMessages();
    return { ok: true };
  }

  async answerInbox(params: { inboxId: string; optionIndex?: number; text?: string }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async createTask(params: { projectId: string; title: string; description?: string }): Promise<FeatureTask> {
    return {
      id: `task-${++this.seq}`,
      projectId: params.projectId,
      title: params.title,
      description: params.description,
      status: 'todo' as TaskStatus,
      threadIds: [],
      updatedAt: new Date().toISOString(),
    };
  }

  async updateTaskStatus(params: { taskId: string; status: TaskStatus }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async remember(params: { projectId: string; text: string }): Promise<{ ok: boolean; note?: MemoryNote }> {
    return {
      ok: true,
      note: {
        id: `note-${++this.seq}`,
        text: params.text,
        source: 'user',
        rev: 1,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      },
    };
  }

  async editMemory(params: {
    projectId: string;
    id: string;
    text: string;
    rev: number;
  }): Promise<{ ok: boolean; note?: MemoryNote; error?: string }> {
    return {
      ok: true,
      note: {
        id: params.id,
        text: params.text,
        source: 'user',
        rev: params.rev + 1,
        updatedAt: new Date().toISOString(),
      },
    };
  }

  async setPinnedFile(params: { projectId: string; path: string; pinned: boolean }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async addContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async removeContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async createProject(params: {
    name: string;
    path: string;
    machine?: string;
    leadAgent?: string;
    leadModel?: string;
  }): Promise<Project> {
    return {
      id: `project-${++this.seq}`,
      name: params.name,
      path: params.path,
      machine: params.machine,
      leadAgent: params.leadAgent,
      leadModel: params.leadModel,
    };
  }

  async setLead(params: { projectId: string; agent?: string; model?: string }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  async setRightPanel(params: { width?: number; open?: boolean }): Promise<{ ok: boolean }> {
    void params;
    return { ok: true };
  }

  onEvent(handler: (ev: PushEvent) => void): () => void {
    this.listeners.add(handler);
    return () => {
      this.listeners.delete(handler);
    };
  }
}

/* ------------------------------------------------------------------ */
/* Preview app                                                         */
/* ------------------------------------------------------------------ */

function resolveTheme(): 'dark' | 'light' {
  const q = new URLSearchParams(window.location.search).get('theme');
  if (q === 'dark' || q === 'light') return q;
  if (typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: dark)').matches) {
    return 'dark';
  }
  return 'light';
}

function PreviewApp() {
  const params = React.useMemo(() => new URLSearchParams(window.location.search), []);
  const [theme, setTheme] = React.useState<'dark' | 'light'>(() => resolveTheme());
  const empty = params.get('empty') === '1';
  const workerParam = params.get('worker');
  const bridge = React.useMemo(() => new MockBridge({ empty }), [empty]);
  const [toast, setToast] = React.useState<string | null>(null);
  const toastTimer = React.useRef<number | null>(null);

  React.useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);

  React.useEffect(() => {
    return () => {
      if (toastTimer.current !== null) window.clearTimeout(toastTimer.current);
    };
  }, []);

  const notify = React.useCallback((message: string) => {
    setToast(message);
    if (toastTimer.current !== null) window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(null), 2200);
  }, []);

  const activeWorkers = workerParam ? WORKERS : undefined;

  return (
    <div className="siu-preview-shell">
      <style>{`
        .siu-preview-shell {
          position: relative;
          width: 100%;
          height: 100%;
          overflow: hidden;
          background: var(--background);
        }
        .siu-preview-toast {
          position: fixed;
          left: 50%;
          bottom: 96px;
          transform: translateX(-50%);
          z-index: 100;
          padding: 6px 14px;
          border: 1px solid var(--border);
          border-radius: 999px;
          background: var(--popover);
          color: var(--popover-foreground);
          font-family: var(--font-sans);
          font-size: 12px;
          font-weight: 500;
          box-shadow: var(--shadow-pop);
          pointer-events: none;
          animation: siu-pop-up 0.15s ease-out;
        }
        .siu-preview-badge {
          position: fixed;
          right: 12px;
          bottom: 12px;
          z-index: 100;
          display: flex;
          align-items: center;
          gap: 6px;
          padding: 3px 6px 3px 4px;
          border: 1px solid var(--border);
          border-radius: 999px;
          background: var(--card);
          color: var(--muted-foreground);
          font-family: var(--font-sans);
          font-size: 10.5px;
          box-shadow: var(--shadow-xs);
          opacity: 0.75;
          transition: opacity 0.15s ease;
        }
        .siu-preview-badge:hover { opacity: 1; }
        .siu-preview-badge button {
          border: none;
          border-radius: 999px;
          background: var(--muted);
          color: var(--foreground);
          font: inherit;
          font-size: 10.5px;
          font-weight: 600;
          padding: 2px 8px;
          cursor: pointer;
        }
        .siu-preview-badge button:hover { background: var(--accent); }
        @media (max-width: 640px) {
          .siu-preview-badge { display: none; }
        }
      `}</style>
      <ChatView
        projectId={PROJECT_ID}
        bridge={bridge}
        activeWorkers={activeWorkers}
        onOpenTask={(id) => notify(`打开任务：${id}`)}
        onOpenThread={(id) => notify(`打开子线程：${id}`)}
        onOpenPanel={(tab) => notify(`切换右侧面板：${tab}`)}
      />
      {toast && (
        <div className="siu-preview-toast" role="status">
          {toast}
        </div>
      )}
      <div className="siu-preview-badge">
        <button type="button" onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}>
          {theme === 'dark' ? 'Dark' : 'Light'}
        </button>
        <span>
          {empty ? 'empty' : 'sample'} · {workerParam ? `worker=${workerParam}` : 'no workers'}
        </span>
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Mount                                                               */
/* ------------------------------------------------------------------ */

const rootEl = document.getElementById('root');
if (rootEl) {
  while (rootEl.firstChild) rootEl.removeChild(rootEl.firstChild);
  document.documentElement.style.height = '100%';
  document.body.style.height = '100%';
  document.body.style.margin = '0';
  rootEl.style.height = '100%';
  createRoot(rootEl).render(
    <React.StrictMode>
      <PreviewApp />
    </React.StrictMode>,
  );
}
