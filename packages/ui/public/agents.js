// SuperIU · View B: Multi-Agent Orchestration
// Exports mountAgents(root, api) -> update(state).
// Renders real task dependencies, progress, blockers, recovery, and tool approvals.

const SVG_NS = 'http://www.w3.org/2000/svg';

const ICONS = {
  graph: 'M2 9h6v6H2zM16 3h6v6h-6zM16 15h6v6h-6zM8 12h4m4-6h-2q-2 0-2 2v8q0 2 2 2h2',
  list: 'M8 5h13M8 12h13M8 19h13M3 5h.5M3 12h.5M3 19h.5',
  right: 'M9 6l6 6-6 6',
  arrow: 'M4 12h16m-7-7 7 7-7 7',
  lock: 'M7 10V7a5 5 0 0110 0v3M6 10h12a2 2 0 012 2v7a2 2 0 01-2 2H6a2 2 0 01-2-2v-7a2 2 0 012-2M12 15v2',
  done: 'M22 12a10 10 0 11-20 0 10 10 0 1120 0M7.5 12l3 3 6-6',
  wait: 'M22 12a10 10 0 11-20 0 10 10 0 1120 0M12 6v6l4 2',
  run: 'M21 12a9 9 0 11-3.2-6.9',
  warn: 'M22 12a10 10 0 11-20 0 10 10 0 1120 0M12 7v6m0 4v.1',
  danger: 'M12 3l9.5 17h-19zM12 9v5m0 3.5v.1',
  shield: 'M12 2l8 3v6c0 6-5 9-8 11-3-2-8-5-8-11V5zM8.5 12l2.5 2.5 4.5-5',
  file: 'M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8zM14 2v6h6M8 13h8M8 17h5',
  plus: 'M12 5v14M5 12h14',
  refresh: 'M3 12a9 9 0 0115.4-6.4L21 8M21 3v5h-5M21 12a9 9 0 01-15.4 6.4L3 16M3 21v-5h5',
  chat: 'M5 18l-2 3V6a3 3 0 013-3h12a3 3 0 013 3v9a3 3 0 01-3 3zM8 9h8M8 13h5',
  fork: 'M6 3v12M18 9a3 3 0 100-6 3 3 0 000 6zM6 21a3 3 0 100-6 3 3 0 000 6zM18 9a9 9 0 01-9 9',
  eye: 'M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12zM12 15a3 3 0 100-6 3 3 0 000 6z',
  play: 'M6 4l13 8-13 8z',
  stop: 'M6 6h12v12H6z',
  branch: 'M6 3v12M18 9a3 3 0 100-6 3 3 0 000 6zM6 21a3 3 0 100-6 3 3 0 000 6zM18 9c0 4.5-4 6-12 6'
};

function icon(name, size = 15, cls = '') {
  const path = ICONS[name] || ICONS.wait;
  return `<svg class="${cls}" aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${path}"/></svg>`;
}

function avatar(kind) {
  const map = {
    lead: ['graph', 'lead'],
    checks: ['shield', 'checks'],
    review: ['fork', 'review'],
    approval: ['lock', 'approval'],
    stuck: ['danger', 'stuck'],
    explore: ['eye', 'explore'],
    work: ['file', 'work']
  };
  const [ic, tone] = map[kind] || map.lead;
  return `<span class="ag-avatar ag-avatar--${tone}" aria-hidden="true">${icon(ic, 18)}</span>`;
}

function taskEmblem(todo) {
  const slot = (todo.ordinal ?? 0) % 6;
  const prefix = todo.stageKind === 'explore' ? 'E' : 'W';
  const num = (todo.ordinal ?? 0) + 1;
  return `<span class="ag-avatar ag-avatar--task" data-slot="${slot}" aria-hidden="true">${prefix}${num}</span>`;
}

function esc(value) {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

const COPY = {
  zh: {
    title: '任务编排',
    graph: '依赖图',
    list: '列表',
    refresh: '刷新状态',
    newTask: '新建任务',
    addReq: '追加需求',
    goChat: '回到主对话',
    goReview: '前往审查',
    goPreview: '打开预览',
    loading: '正在同步编排状态…',
    noFeatureSpot: '暂无编排任务',
    approvalsSpot: (n) => `${n} 项待授权`,
    stuckSpot: '编排阻塞，需处理',
    readySpot: '审查就绪，待批准',
    planningSpot: '组长规划中',
    verifyingSpot: '自动检查运行中',
    landingSpot: '正在合入本地分支',
    runningSpot: (done, total) => (total ? `执行中 · ${done}/${total}` : '执行中'),
    mergedSpot: '已合入本地',
    cancelledSpot: '已取消',
    status: {
      planning: '规划中',
      running: '运行中',
      queued: '排队中',
      verifying: '检查中',
      ready: '待批准',
      landing: '合入中',
      stuck: '已阻塞',
      merged: '已合入',
      cancelled: '已取消',
      done: '已完成',
      wait: '等待中',
      warn: '待处理',
      error: '检查失败'
    },
    roles: {
      lead: ['组长规划', '需求拆解'],
      explore: ['探索任务', '只读调研'],
      work: ['实现任务', '代码改动'],
      checks: ['自动检查', '隔离验证'],
      review: ['审阅合入', '本地落盘'],
      approval: ['工具授权', '主对话审批'],
      stuck: ['阻塞恢复', '需要人工确认'],
      compose: ['新建编排', '需求与验收']
    },
    taskRole: (kind, parallel, idx) =>
      kind === 'explore'
        ? `${parallel ? '并行探索' : '探索任务'} #${idx + 1}`
        : `${parallel ? '并行实现' : '顺序实现'} #${idx + 1}`,
    stageKind: { explore: '探索', work: '实现' },
    stageLabel: (i) => `阶段 ${i + 1}`,
    checksReviewGroup: '自动检查与审查',
    leadTitle: '需求拆解与调度',
    leadSummary: (planned, total, rounds) =>
      total ? `已规划 ${planned}/${total} 项需求 · 第 ${rounds} 轮` : '等待提交需求',
    checksTitle: '运行工作区检查',
    checksWait: '等待全部阶段完成',
    checksRunning: '正在隔离副本执行检查命令',
    checksPassed: '检查已通过，进入审查',
    checksFailed: '检查未通过，等待修复或处理',
    reviewTitle: '审查并合入本地分支',
    reviewWait: '等待任务与检查全部完成',
    reviewReady: '改动已就绪，请前往审查决定',
    reviewLanding: '正在将改动合入本地分支',
    reviewMerged: (sha) => `已合入本地 (${sha})`,
    reviewCancelled: '任务已取消，原分支未改动',
    parallel: '无前置 · 可并行',
    dependsShort: (deps) => `前置: ${deps.join(', ')}`,
    findingsShort: (n) => `${n} 条调研结论`,
    eventsTitle: '实时进度与状态',
    eventsEmpty: '暂无活动记录。提交需求或触发工具授权后将在此实时显示。',
    eventApproval: '待授权',
    eventStuck: '阻塞',
    eventRunning: '运行中',
    eventChecks: '检查',
    eventReview: '审查',
    eventRequest: '需求',
    approvalBannerTitle: (n) => `主对话有 ${n} 项工具调用等待你的授权`,
    approvalBannerSub: '工具授权在对话中完成，不会自动放行。',
    openInChat: '去对话审批',
    inspect: '查看详情',
    stuckBannerTitle: '编排已暂停，需要你确认后再继续',
    emptyTitle: '发起多 Agent 协作编排',
    emptyDesc: '将明确的需求和验收标准交给编排引擎：组长拆解阶段依赖，多个子任务在隔离副本中并行执行，运行检查通过后再由你审查合入。',
    emptySteps: [
      ['1. 拆解依赖', '组长按阶段拆解探索与实现任务，文件冲突显式串联。'],
      ['2. 隔离执行', '在独立候选副本中运行，批准合入前不改动当前分支。'],
      ['3. 审查落盘', '自动检查通过后生成审查卡，由你批准或退回修改。']
    ],
    errorTitle: '编排服务当前不可用',
    errorHint: '以下为服务端返回的真实状态。你仍可查看待授权项或回到主对话继续工作。',
    panel: {
      requests: '需求与验收标准',
      pendingPlan: '待规划',
      planned: '已规划',
      workspaceChecks: '工作区默认检查',
      upstream: '前置依赖',
      downstream: '后续任务',
      findings: '探索结论',
      checkOutput: '检查输出',
      diffStat: '改动摘要',
      diffFull: '完整改动差异',
      loadDiff: '查看改动差异',
      reloadDiff: '刷新差异',
      loadingDiff: '正在获取差异…',
      noDiff: '当前候选与基线之间尚无代码改动。',
      waitingFor: '前置阶段与检查',
      openReviewCta: '前往审查并决策',
      openApprovalCta: '打开聊天审批卡',
      resumeCta: '确认并恢复编排',
      cancelCta: '取消编排',
      confirmCancelText: (id) => `确认取消编排 ${id}？正在运行的子任务将停止，当前本地分支保持不变。`,
      confirmCancelBtn: '确认取消',
      keepRunningBtn: '暂不取消',
      explainLead: '追加需求会在当前阶段完成后由组长统一规划，不会打断正在执行的子任务。',
      explainTodo: (done, total) => `所属阶段已完成 ${done}/${total} 项任务，每个任务在隔离快照中执行。`,
      explainChecks: '检查命令在候选副本上运行，未通过时组长最多自动规划 3 轮修复。',
      explainReviewReady: '批准合入或退回修改均在「审查」视图使用当前审批卡完成。',
      explainReviewWait: '全部阶段和自动检查通过后，才会生成可供决策的审查卡。',
      explainReviewDone: '改动已合入本地分支；如需继续迭代，可发起新的编排任务。',
      explainApproval: '点击下方按钮直接定位到主对话中的对应审批卡，由你亲自决定是否放行。',
      explainStuckConfirm: '请先查看改动差异并确认旧检查进程已停止，确认安全后再恢复编排。',
      explainStuckHard: '该异常无法自动恢复。请检查已有改动，取消本次编排后重新发起。',
      confirmCode: '恢复确认码',
      approvalReasonFallback: '该工具请求执行敏感操作，等待你的明确授权。',
      approvalEmpty: '当前没有待处理的工具授权。',
      reviewCardId: '当前审批卡',
      branchInfo: '目标分支',
      roundsInfo: (n) => `第 ${n} 轮规划`,
      noDeps: '无前置依赖，阶段开始后可立即并行执行。',
      todoStatusExplain: {
        done: '该子任务已完成并提交到候选快照。',
        running: '子 Agent 正在执行此任务。',
        queued: '前置依赖已满足，正在等待并发执行槽位。',
        wait: '正在等待前置任务完成。',
        stuck: '编排进入阻塞状态，已暂停执行。',
        cancelled: '编排已取消，该任务未执行。'
      }
    },
    compose: {
      newTitle: '新建编排任务',
      newDesc: '输入本次开发目标与可选的验收标准，交由组长拆解阶段并并行执行。',
      addTitle: (id) => `向任务 ${id} 追加需求`,
      addDesc: '新需求会追加到当前编排队列中，等待组长规划执行。',
      blockedTitle: '当前状态暂不可追加需求',
      blockedDesc: '编排处于阻塞或合入中状态，请先处理恢复或取消后再提交新需求。',
      goalLabel: '目标需求',
      goalPlaceholder: '例如：为设置面板补充快捷键说明并保持中英文一致',
      criteriaLabel: '验收标准（可选，每行一条）',
      criteriaPlaceholder: '每行填写一条具体验收条件，将自动用 | 拼接发送',
      previewLabel: '将发送命令',
      submitNew: '启动编排',
      submitAdd: '追加需求',
      back: '返回详情',
      explainNew: '提交后仅在隔离副本中工作，未经你在「审查」批准不会改动原分支。',
      explainAdd: '提交完整 /feature add 命令并立即同步状态。'
    }
  },
  en: {
    title: 'Orchestration',
    graph: 'Graph',
    list: 'List',
    refresh: 'Refresh',
    newTask: 'New task',
    addReq: 'Add requirement',
    goChat: 'Back to Chat',
    goReview: 'Open Review',
    goPreview: 'Open Preview',
    loading: 'Syncing orchestration state…',
    noFeatureSpot: 'No active orchestration',
    approvalsSpot: (n) => `${n} approval${n > 1 ? 's' : ''} needed`,
    stuckSpot: 'Blocked · Action needed',
    readySpot: 'Ready for review',
    planningSpot: 'Lead planning',
    verifyingSpot: 'Running checks',
    landingSpot: 'Merging locally',
    runningSpot: (done, total) => (total ? `Running · ${done}/${total}` : 'Running'),
    mergedSpot: 'Merged locally',
    cancelledSpot: 'Cancelled',
    status: {
      planning: 'Planning',
      running: 'Running',
      queued: 'Queued',
      verifying: 'Verifying',
      ready: 'Ready',
      landing: 'Landing',
      stuck: 'Blocked',
      merged: 'Merged',
      cancelled: 'Cancelled',
      done: 'Done',
      wait: 'Waiting',
      warn: 'Pending',
      error: 'Failed'
    },
    roles: {
      lead: ['Lead Planner', 'Planning'],
      explore: ['Explore', 'Read-only'],
      work: ['Worker', 'Implementation'],
      checks: ['Checks', 'Verification'],
      review: ['Review', 'Local Merge'],
      approval: ['Approval', 'Chat Gate'],
      stuck: ['Recovery', 'Manual Check'],
      compose: ['New Feature', 'Goal & Criteria']
    },
    taskRole: (kind, parallel, idx) =>
      kind === 'explore'
        ? `${parallel ? 'Parallel explore' : 'Explore'} #${idx + 1}`
        : `${parallel ? 'Parallel worker' : 'Sequential worker'} #${idx + 1}`,
    stageKind: { explore: 'Explore', work: 'Work' },
    stageLabel: (i) => `Stage ${i + 1}`,
    checksReviewGroup: 'Checks & Review',
    leadTitle: 'Plan stages & dependencies',
    leadSummary: (planned, total, rounds) =>
      total ? `${planned}/${total} requests planned · Round ${rounds}` : 'Waiting for a requirement',
    checksTitle: 'Run workspace checks',
    checksWait: 'Waiting for all stages to finish',
    checksRunning: 'Running check command on candidate worktree',
    checksPassed: 'All checks passed · ready for review',
    checksFailed: 'Checks failed · waiting for repair or action',
    reviewTitle: 'Review & merge to branch',
    reviewWait: 'Waiting on stages and checks',
    reviewReady: 'Candidate ready · decide in Review',
    reviewLanding: 'Merging candidate into local branch',
    reviewMerged: (sha) => `Merged locally (${sha})`,
    reviewCancelled: 'Cancelled · original branch unchanged',
    parallel: 'No deps · parallel',
    dependsShort: (deps) => `After: ${deps.join(', ')}`,
    findingsShort: (n) => `${n} finding${n > 1 ? 's' : ''}`,
    eventsTitle: 'Live progress & status',
    eventsEmpty: 'No active events yet. Start an orchestration or approve pending tools to see progress here.',
    eventApproval: 'Approval',
    eventStuck: 'Blocked',
    eventRunning: 'Running',
    eventChecks: 'Checks',
    eventReview: 'Review',
    eventRequest: 'Request',
    approvalBannerTitle: (n) => `${n} tool call${n > 1 ? 's' : ''} waiting for approval in Chat`,
    approvalBannerSub: 'Tool permissions are granted explicitly in the Chat approval card.',
    openInChat: 'Open in Chat',
    inspect: 'Details',
    stuckBannerTitle: 'Orchestration paused · review before continuing',
    emptyTitle: 'Start multi-agent orchestration',
    emptyDesc: 'Submit a goal and optional acceptance criteria. The Lead plans staged tasks, workers run concurrently in an isolated candidate, checks verify the result, and you approve before merging.',
    emptySteps: [
      ['1. Plan DAG', 'Lead splits explore and work stages with explicit file dependencies.'],
      ['2. Isolated run', 'Workers edit an isolated candidate; your branch stays untouched until approval.'],
      ['3. Review & land', 'Passing checks produce a review card for explicit approve or reject.']
    ],
    errorTitle: 'Orchestration unavailable',
    errorHint: 'Exact message returned by the server. You can still inspect pending approvals or return to Chat.',
    panel: {
      requests: 'Requests & Acceptance',
      pendingPlan: 'Queued',
      planned: 'Planned',
      workspaceChecks: 'Workspace checks',
      upstream: 'Depends on',
      downstream: 'Unblocks',
      findings: 'Findings',
      checkOutput: 'Check output',
      diffStat: 'Change summary',
      diffFull: 'Candidate diff',
      loadDiff: 'Inspect diff',
      reloadDiff: 'Refresh diff',
      loadingDiff: 'Loading diff…',
      noDiff: 'No code changes between base and candidate yet.',
      waitingFor: 'Upstream stages & checks',
      openReviewCta: 'Open in Review',
      openApprovalCta: 'Open approval card in Chat',
      resumeCta: 'Confirm & resume',
      cancelCta: 'Cancel orchestration',
      confirmCancelText: (id) => `Cancel feature ${id}? Active workers will stop and your local branch stays unchanged.`,
      confirmCancelBtn: 'Confirm cancel',
      keepRunningBtn: 'Keep running',
      explainLead: 'Added requirements are planned by the Lead after the current stage finishes without interrupting active workers.',
      explainTodo: (done, total) => `${done}/${total} tasks completed in this stage. Each worker edits an isolated snapshot.`,
      explainChecks: 'Checks run on the candidate commit. If they fail, the Lead plans up to 3 repair rounds.',
      explainReviewReady: 'Approve or request changes in the Review view using the active revision card.',
      explainReviewWait: 'A review card is created only after every stage and workspace check passes.',
      explainReviewDone: 'Changes are merged locally. Start a new feature whenever you are ready.',
      explainApproval: 'Click below to jump straight to the matching approval card in Chat.',
      explainStuckConfirm: 'Inspect the diff and confirm any previous check process has stopped before resuming.',
      explainStuckHard: 'This state cannot resume automatically. Inspect saved changes, cancel, and start a new feature.',
      confirmCode: 'Recovery code',
      approvalReasonFallback: 'This tool requires your explicit approval before running.',
      approvalEmpty: 'No pending tool approvals.',
      reviewCardId: 'Review card',
      branchInfo: 'Target branch',
      roundsInfo: (n) => `Lead round ${n}`,
      noDeps: 'No dependencies; eligible to run concurrently as soon as this stage starts.',
      todoStatusExplain: {
        done: 'Completed and committed to the candidate snapshot.',
        running: 'A worker agent is currently executing this task.',
        queued: 'Dependencies satisfied; waiting for an open worker slot.',
        wait: 'Waiting for upstream dependencies to finish.',
        stuck: 'Paused because orchestration entered a blocked state.',
        cancelled: 'Orchestration was cancelled before completion.'
      }
    },
    compose: {
      newTitle: 'New orchestration',
      newDesc: 'Describe the goal and optional acceptance criteria for the Lead to plan and execute.',
      addTitle: (id) => `Add requirement to ${id}`,
      addDesc: 'Appends a new requirement to the active orchestration for the Lead to plan.',
      blockedTitle: 'Cannot add requirements right now',
      blockedDesc: 'Orchestration is blocked or landing. Resolve recovery or cancel before adding work.',
      goalLabel: 'Goal',
      goalPlaceholder: 'e.g. Add keyboard shortcut hints to Settings in both Chinese and English',
      criteriaLabel: 'Acceptance criteria (optional, one per line)',
      criteriaPlaceholder: 'One concrete criterion per line (joined with | automatically)',
      previewLabel: 'Command to send',
      submitNew: 'Start orchestration',
      submitAdd: 'Append requirement',
      back: 'Back to details',
      explainNew: 'Runs on an isolated candidate. Your branch is untouched until you approve in Review.',
      explainAdd: 'Sends a full /feature add command and refreshes state.'
    }
  }
};

function toneForStatus(st) {
  switch (st) {
    case 'running':
    case 'planning':
    case 'verifying':
    case 'landing':
    case 'queued':
      return 'run';
    case 'done':
    case 'merged':
      return 'done';
    case 'ready':
      return 'ready';
    case 'warn':
      return 'warn';
    case 'stuck':
    case 'error':
      return 'danger';
    default:
      return 'wait';
  }
}

function iconForStatus(st) {
  switch (st) {
    case 'running':
    case 'planning':
    case 'verifying':
    case 'landing':
      return 'run';
    case 'done':
    case 'merged':
    case 'ready':
      return 'done';
    case 'warn':
      return 'warn';
    case 'stuck':
    case 'error':
      return 'danger';
    default:
      return 'wait';
  }
}

function badgeHtml(st, label, isLock = false) {
  const tone = toneForStatus(st);
  const ic = isLock ? 'lock' : iconForStatus(st);
  const spin = ['running', 'planning', 'verifying', 'landing'].includes(st) ? 'ag-spin' : '';
  return `<span class="ag-badge" data-tone="${tone}">${icon(ic, 13, spin)}${esc(label)}</span>`;
}

function meterHtml(done, total, tone = '') {
  const count = Math.max(1, Math.min(total || 1, 10));
  const lit = total > 0 ? Math.round((done / total) * count) : 0;
  const cls = tone === 'done' ? 'is-done' : tone === 'danger' ? 'is-danger' : '';
  let cells = '';
  for (let i = 0; i < count; i++) {
    cells += `<i class="${i < lit ? 'is-lit' : ''}"></i>`;
  }
  return `<span class="ag-meter ${cls}" aria-hidden="true">${cells}</span>`;
}

function computeStageLayout(stage) {
  const todos = Array.isArray(stage.todos) ? stage.todos : [];
  const byKey = new Map(todos.map((t) => [t.key, t]));
  const depthMap = new Map();
  const visiting = new Set();

  function getDepth(key) {
    if (depthMap.has(key)) return depthMap.get(key);
    if (visiting.has(key)) return 0; // cycle guard
    visiting.add(key);
    const task = byKey.get(key);
    let d = 0;
    if (task && Array.isArray(task.dependsOn)) {
      for (const dep of task.dependsOn) {
        if (byKey.has(dep)) d = Math.max(d, getDepth(dep) + 1);
      }
    }
    visiting.delete(key);
    depthMap.set(key, d);
    return d;
  }

  const dependents = new Map(todos.map((t) => [t.key, []]));
  let maxDepth = 0;
  for (const t of todos) {
    const d = getDepth(t.key);
    if (d > maxDepth) maxDepth = d;
    for (const dep of t.dependsOn || []) {
      if (dependents.has(dep)) dependents.get(dep).push(t.key);
    }
  }

  const columns = [];
  for (let d = 0; d <= maxDepth; d++) {
    columns.push(todos.filter((t) => depthMap.get(t.key) === d));
  }
  const roots = columns[0] || [];
  const leaves = todos.filter((t) => (dependents.get(t.key) || []).length === 0);
  return { columns, roots, leaves: leaves.length ? leaves : todos.slice(-1), dependents, byKey };
}

function buildModel(state) {
  const english = Boolean(state.english);
  const c = english ? COPY.en : COPY.zh;
  const raw = state.feature;
  const hasFeature = Boolean(raw && typeof raw === 'object' && raw.id && raw.status);
  const feature = hasFeature ? raw : null;
  const approvals = Array.isArray(state.approvals) ? state.approvals.filter(Boolean) : [];
  const stagesRaw = feature && Array.isArray(feature.stages) ? feature.stages : [];
  const runningSet = new Set(feature && Array.isArray(feature.runningKeys) ? feature.runningKeys : []);
  const activeStage = feature && typeof feature.activeStage === 'number' ? feature.activeStage : -1;
  const requests = feature && Array.isArray(feature.requests) ? feature.requests : [];
  const planned = feature && typeof feature.planned === 'number' ? feature.planned : 0;
  const rounds = feature && typeof feature.rounds === 'number' ? feature.rounds : 0;

  let totalTodos = 0;
  let doneTodos = 0;
  let firstRunningId = null;
  let firstPendingId = null;
  const todoIndex = new Map();

  const stages = stagesRaw.map((stage, sIdx) => {
    const doneSet = new Set(Array.isArray(stage.done) ? stage.done : []);
    const layout = computeStageLayout(stage);
    const colSizeByKey = new Map();
    for (const col of layout.columns) {
      for (const item of col) colSizeByKey.set(item.key, col.length);
    }
    const todos = (stage.todos || []).map((t, tIdx) => {
      totalTodos++;
      const deps = Array.isArray(t.dependsOn) ? t.dependsOn.filter((d) => layout.byKey.has(d)) : [];
      const isDone = doneSet.has(t.key);
      if (isDone) doneTodos++;
      let status = 'wait';
      if (isDone) status = 'done';
      else if (feature.status === 'cancelled') status = 'cancelled';
      else if (sIdx === activeStage && runningSet.has(t.key)) status = 'running';
      else if (feature.status === 'stuck' && (sIdx === activeStage || activeStage === -1)) {
        status = deps.every((d) => doneSet.has(d)) ? 'stuck' : 'wait';
      } else if (sIdx === activeStage && deps.every((d) => doneSet.has(d))) {
        status = 'queued';
      }
      const id = `todo:${sIdx}:${t.key}`;
      if (status === 'running' && !firstRunningId) firstRunningId = id;
      if (!isDone && !firstPendingId) firstPendingId = id;
      const item = {
        id,
        ordinal: tIdx,
        parallel: (colSizeByKey.get(t.key) || 1) > 1,
        stageIdx: sIdx,
        stageName: stage.name,
        stageKind: stage.kind === 'explore' ? 'explore' : 'work',
        key: t.key,
        goal: t.goal,
        dependsOn: deps,
        dependents: layout.dependents.get(t.key) || [],
        status
      };
      todoIndex.set(id, item);
      return item;
    });

    const isActive = sIdx === activeStage && feature.status === 'running';
    const isStuck = feature.status === 'stuck' && sIdx === activeStage;
    return {
      index: sIdx,
      name: stage.name,
      kind: stage.kind === 'explore' ? 'explore' : 'work',
      doneCount: doneSet.size,
      totalCount: todos.length,
      findings: Array.isArray(stage.findings) ? stage.findings : [],
      todos,
      byKey: new Map(todos.map((t) => [t.key, t])),
      columns: layout.columns.map((col) => col.map((t) => todos.find((x) => x.key === t.key))),
      roots: layout.roots.map((t) => todos.find((x) => x.key === t.key)),
      leaves: layout.leaves.map((t) => todos.find((x) => x.key === t.key)),
      isActive,
      isStuck
    };
  });

  // Derive Lead / Checks / Review statuses
  let leadStatus = 'wait';
  let checksStatus = 'wait';
  let reviewStatus = 'wait';

  if (feature) {
    if (feature.status === 'planning') leadStatus = 'planning';
    else if (feature.status === 'stuck' && stages.length === 0) leadStatus = 'stuck';
    else if (feature.status === 'cancelled') leadStatus = 'cancelled';
    else if (planned < requests.length) leadStatus = 'warn';
    else if (stages.length > 0) leadStatus = 'done';

    if (feature.status === 'verifying') checksStatus = 'verifying';
    else if (feature.checks?.ok === true) checksStatus = 'done';
    else if (feature.checks?.ok === false) checksStatus = 'error';
    else if (feature.status === 'stuck' && totalTodos > 0 && doneTodos === totalTodos && !feature.checks?.ok) {
      checksStatus = 'stuck';
    } else if (feature.status === 'cancelled') checksStatus = 'cancelled';

    if (feature.status === 'merged') reviewStatus = 'merged';
    else if (feature.status === 'ready') reviewStatus = 'ready';
    else if (feature.status === 'landing') reviewStatus = 'landing';
    else if (feature.status === 'cancelled') reviewStatus = 'cancelled';
    else if (feature.status === 'stuck' && feature.checks?.ok) reviewStatus = 'stuck';
  }

  // Priority target ("Which task is waiting on you?")
  let priority = { sel: 'compose', tone: 'wait', text: c.noFeatureSpot };
  if (approvals.length > 0) {
    priority = { sel: 'approval', tone: 'warn', text: c.approvalsSpot(approvals.length) };
  } else if (feature) {
    switch (feature.status) {
      case 'stuck':
        priority = { sel: 'stuck', tone: 'danger', text: c.stuckSpot };
        break;
      case 'ready':
        priority = { sel: 'review', tone: 'ready', text: c.readySpot };
        break;
      case 'verifying':
        priority = { sel: 'checks', tone: 'run', text: c.verifyingSpot };
        break;
      case 'planning':
        priority = { sel: 'lead', tone: 'run', text: c.planningSpot };
        break;
      case 'landing':
        priority = { sel: 'review', tone: 'run', text: c.landingSpot };
        break;
      case 'running':
        priority = {
          sel: firstRunningId || firstPendingId || 'lead',
          tone: 'run',
          text: c.runningSpot(doneTodos, totalTodos)
        };
        break;
      case 'merged':
        priority = { sel: 'review', tone: 'done', text: c.mergedSpot };
        break;
      case 'cancelled':
        priority = { sel: 'lead', tone: 'wait', text: c.cancelledSpot };
        break;
    }
  } else if (state.loading) {
    priority = { sel: 'compose', tone: 'run', text: c.loading };
  }

  // Build edges for SVG dependency graph
  const edges = [];
  if (feature) {
    if (stages.length === 0) {
      edges.push({ from: 'lead', to: 'checks', status: leadStatus });
    } else {
      for (const root of stages[0].roots) {
        if (root) edges.push({ from: 'lead', to: root.id, status: leadStatus });
      }
      for (let s = 0; s < stages.length; s++) {
        const st = stages[s];
        for (const t of st.todos) {
          for (const depKey of t.dependsOn) {
            const dep = st.byKey.get(depKey);
            if (dep) edges.push({ from: dep.id, to: t.id, status: dep.status });
          }
        }
        if (s + 1 < stages.length) {
          const next = stages[s + 1];
          const fromList = st.leaves.filter(Boolean);
          const toList = next.roots.filter(Boolean);
          if (fromList.length * toList.length <= 6) {
            for (const a of fromList) {
              for (const b of toList) {
                edges.push({ from: a.id, to: b.id, status: a.status });
              }
            }
          } else {
            edges.push({
              bus: true,
              fromIds: fromList.map((x) => x.id),
              toIds: toList.map((x) => x.id),
              status: st.doneCount === st.totalCount ? 'done' : st.isStuck ? 'stuck' : st.isActive ? 'running' : 'wait'
            });
          }
        }
      }
      const last = stages[stages.length - 1];
      for (const leaf of last.leaves) {
        if (leaf) edges.push({ from: leaf.id, to: 'checks', status: leaf.status });
      }
    }
    edges.push({ from: 'checks', to: 'review', status: checksStatus });
  }

  // Build real progress / activity rows (no fake timestamps or mock events)
  const feed = [];
  for (let i = 0; i < approvals.length; i++) {
    const a = approvals[i];
    feed.push({
      sel: 'approval',
      tone: 'warn',
      who: c.eventApproval,
      text: `${a.name}${a.reason ? ` · ${a.reason}` : ''}`
    });
  }
  if (feature) {
    if (feature.status === 'stuck') {
      feed.push({
        sel: 'stuck',
        tone: 'danger',
        who: c.eventStuck,
        text: (feature.error || c.stuckBannerTitle).split('\n')[0]
      });
    }
    if (feature.status === 'ready') {
      feed.push({
        sel: 'review',
        tone: 'ready',
        who: c.eventReview,
        text: c.reviewReady
      });
    }
    for (const st of stages) {
      for (const t of st.todos) {
        if (t.status === 'running') {
          feed.push({
            sel: t.id,
            tone: 'run',
            who: c.eventRunning,
            text: `${st.name} · ${t.goal}`
          });
        }
      }
    }
    if (feature.status === 'verifying') {
      feed.push({ sel: 'checks', tone: 'run', who: c.eventChecks, text: c.checksRunning });
    } else if (feature.checks) {
      feed.push({
        sel: 'checks',
        tone: feature.checks.ok ? 'done' : 'danger',
        who: c.eventChecks,
        text: feature.checks.ok ? c.checksPassed : c.checksFailed
      });
    }
    for (let i = requests.length - 1; i >= 0; i--) {
      const r = requests[i];
      feed.push({
        sel: 'lead',
        tone: i < planned ? 'done' : 'warn',
        who: c.eventRequest,
        text: `${r.goal}${i >= planned ? ` (${c.panel.pendingPlan})` : ''}`
      });
    }
  }

  const canCreate = !feature || ['merged', 'cancelled'].includes(feature.status);
  const canAdd = Boolean(feature && ['planning', 'running', 'verifying', 'ready'].includes(feature.status));
  const canCancel = Boolean(feature && !['merged', 'cancelled'].includes(feature.status));
  const hasDiff = Boolean(feature && feature.head && feature.base && feature.head !== feature.base);

  return {
    english,
    c,
    feature,
    hasFeature,
    loading: Boolean(state.loading),
    error: typeof state.error === 'string' ? state.error.trim() : '',
    busy: Boolean(state.busy),
    active: Boolean(state.active),
    approvals,
    requests,
    planned,
    rounds,
    stages,
    todoIndex,
    totalTodos,
    doneTodos,
    leadStatus,
    checksStatus,
    reviewStatus,
    priority,
    edges,
    feed: feed.slice(0, 6),
    canCreate,
    canAdd,
    canCancel,
    hasDiff
  };
}

function cleanLine(str) {
  return String(str || '').replace(/\r?\n/g, ' ').replace(/\s+/g, ' ').trim();
}

function buildFeatureCommand(model, goalRaw, criteriaRaw) {
  const goal = cleanLine(goalRaw);
  if (!goal) return '';
  const criteria = String(criteriaRaw || '')
    .split(/\r?\n/)
    .map(cleanLine)
    .filter(Boolean);
  const tail = criteria.length ? `${goal} | ${criteria.join(' | ')}` : goal;
  if (model.canAdd && model.feature) {
    return `/feature add ${model.feature.id} ${tail}`;
  }
  return `/feature new ${tail}`;
}

function formatDiffHtml(diffText) {
  const lines = String(diffText || '').split('\n');
  return lines
    .map((line) => {
      let cls = '';
      if (line.startsWith('diff --git ') || line.startsWith('+++ ') || line.startsWith('--- ')) {
        cls = 'ag-diff-line--file';
      } else if (line.startsWith('@@')) {
        cls = 'ag-diff-line--hunk';
      } else if (line.startsWith('+')) {
        cls = 'ag-diff-line--add';
      } else if (line.startsWith('-')) {
        cls = 'ag-diff-line--del';
      }
      return `<div class="ag-diff-line ${cls}">${esc(line || ' ')}</div>`;
    })
    .join('');
}

export function mountAgents(root, api = {}) {
  root.innerHTML = '';

  // Persistent layout skeleton so compose inputs, focus, and scroll survive updates
  const layout = document.createElement('div');
  layout.className = 'ag-layout';

  const left = document.createElement('div');
  left.className = 'ag-left';

  const map = document.createElement('section');
  map.className = 'ag-map';

  const tools = document.createElement('div');
  tools.className = 'ag-tools';

  const banners = document.createElement('div');
  banners.className = 'ag-banners';

  const canvas = document.createElement('div');
  canvas.className = 'ag-canvas';

  map.append(tools, banners, canvas);

  const events = document.createElement('section');
  events.className = 'ag-events';

  left.append(map, events);

  const panel = document.createElement('aside');
  panel.className = 'ag-panel';

  const panelHead = document.createElement('div');
  panelHead.className = 'ag-panel-head';

  const panelScroll = document.createElement('div');
  panelScroll.className = 'ag-panel-scroll';

  const panelContent = document.createElement('div');
  panelContent.className = 'ag-panel-content';

  // Persistent compose form (never recreated on update())
  const composeBox = document.createElement('form');
  composeBox.className = 'ag-compose-box';
  composeBox.hidden = true;
  composeBox.noValidate = true;

  const composeIntro = document.createElement('div');
  composeIntro.className = 'ag-intro';
  const composeTitle = document.createElement('h2');
  composeTitle.tabIndex = -1;
  const composeDesc = document.createElement('p');
  composeIntro.append(composeTitle, composeDesc);

  const goalField = document.createElement('div');
  goalField.className = 'ag-field';
  const goalLabel = document.createElement('label');
  goalLabel.className = 'ag-label';
  goalLabel.htmlFor = 'ag-goal-input';
  const goalInput = document.createElement('textarea');
  goalInput.id = 'ag-goal-input';
  goalInput.className = 'ag-textarea';
  goalInput.maxLength = 4000;
  goalInput.rows = 3;
  goalField.append(goalLabel, goalInput);

  const criteriaField = document.createElement('div');
  criteriaField.className = 'ag-field';
  const criteriaLabel = document.createElement('label');
  criteriaLabel.className = 'ag-label';
  criteriaLabel.htmlFor = 'ag-criteria-input';
  const criteriaInput = document.createElement('textarea');
  criteriaInput.id = 'ag-criteria-input';
  criteriaInput.className = 'ag-textarea ag-textarea--sm';
  criteriaInput.maxLength = 4000;
  criteriaInput.rows = 3;
  criteriaField.append(criteriaLabel, criteriaInput);

  const previewField = document.createElement('div');
  previewField.className = 'ag-field';
  const previewLabel = document.createElement('span');
  previewLabel.className = 'ag-label';
  const previewCmd = document.createElement('div');
  previewCmd.className = 'ag-cmd-preview';
  previewField.append(previewLabel, previewCmd);

  const composeError = document.createElement('div');
  composeError.className = 'ag-well ag-well--danger';
  composeError.hidden = true;

  composeBox.append(composeIntro, goalField, criteriaField, previewField, composeError);
  panelScroll.append(panelContent, composeBox);

  const panelBottom = document.createElement('div');
  panelBottom.className = 'ag-panel-bottom';

  panel.append(panelHead, panelScroll, panelBottom);

  const srStatus = document.createElement('div');
  srStatus.className = 'ag-sr';
  srStatus.setAttribute('role', 'status');
  srStatus.setAttribute('aria-live', 'polite');

  layout.append(left, panel);
  root.append(layout, srStatus);

  // Local UI state preserved across update() calls
  const narrowMedia = window.matchMedia ? window.matchMedia('(max-width: 640px)') : null;
  let state = {
    feature: null,
    loading: false,
    error: '',
    busy: false,
    english: false,
    active: false,
    approvals: [],
    comparison: null
  };
  let model = buildModel(state);
  let mode = 'graph'; // 'graph' | 'list'
  let userSelected = null;
  let currentSel = 'compose';
  let confirmingCancel = false;
  let submitting = false;
  let localFormError = '';
  let lastFeatureId = null;
  let lastFeatureHead = null;
  let lastRenderSig = '';
  let diffState = { head: '', open: false, loading: false, text: '', error: '' };
  let wireRaf = 0;

  function effectiveMode() {
    if (narrowMedia && narrowMedia.matches) return 'list';
    return mode;
  }

  function isValidSelection(sel, m) {
    if (!sel) return false;
    if (sel === 'compose') return true;
    if (sel === 'approval') return m.approvals.length > 0;
    if (!m.hasFeature) return false;
    if (sel === 'lead' || sel === 'checks' || sel === 'review') return true;
    if (sel === 'stuck') return m.feature.status === 'stuck';
    if (sel.startsWith('todo:')) return m.todoIndex.has(sel);
    return false;
  }

  function resolveSelection(m) {
    if (isValidSelection(userSelected, m)) return userSelected;
    return m.priority.sel;
  }

  function updateComposeFields() {
    const { c } = model;
    const editable = model.canCreate || model.canAdd;
    if (model.canAdd && model.feature) {
      composeTitle.textContent = c.compose.addTitle(model.feature.id);
      composeDesc.textContent = c.compose.addDesc;
    } else if (model.canCreate) {
      composeTitle.textContent = c.compose.newTitle;
      composeDesc.textContent = c.compose.newDesc;
    } else {
      composeTitle.textContent = c.compose.blockedTitle;
      composeDesc.textContent = c.compose.blockedDesc;
    }
    goalLabel.textContent = c.compose.goalLabel;
    goalInput.placeholder = c.compose.goalPlaceholder;
    criteriaLabel.textContent = c.compose.criteriaLabel;
    criteriaInput.placeholder = c.compose.criteriaPlaceholder;
    previewLabel.textContent = c.compose.previewLabel;

    goalField.hidden = !editable;
    criteriaField.hidden = !editable;
    previewField.hidden = !editable;
    goalInput.disabled = model.busy || submitting || !editable;
    criteriaInput.disabled = model.busy || submitting || !editable;

    const cmd = editable ? buildFeatureCommand(model, goalInput.value, criteriaInput.value) : '';
    previewCmd.textContent = cmd || (model.canAdd && model.feature ? `/feature add ${model.feature.id} …` : '/feature new …');

    composeError.hidden = !localFormError;
    if (localFormError) composeError.textContent = localFormError;

    const submitBtn = panelBottom.querySelector('[data-act="submit-compose"]');
    if (submitBtn) {
      submitBtn.disabled = model.busy || submitting || !editable || !cmd;
    }
  }

  async function submitCompose() {
    if (model.busy || submitting) return;
    if (!model.canCreate && !model.canAdd) return;
    const cmd = buildFeatureCommand(model, goalInput.value, criteriaInput.value);
    if (!cmd) return;
    submitting = true;
    localFormError = '';
    updateComposeFields();
    renderPanelBottom();
    try {
      const ok = await api.run?.(cmd);
      if (ok) {
        goalInput.value = '';
        criteriaInput.value = '';
        userSelected = null;
        confirmingCancel = false;
      }
    } catch (err) {
      localFormError = err?.message || String(err);
    } finally {
      submitting = false;
      renderAll(true);
    }
  }

  async function runCommand(cmd) {
    if (model.busy || submitting || !cmd) return false;
    submitting = true;
    renderPanelBottom();
    try {
      const ok = await api.run?.(cmd);
      if (ok) confirmingCancel = false;
      return Boolean(ok);
    } catch {
      return false;
    } finally {
      submitting = false;
      renderAll(true);
    }
  }

  async function loadDiff(force = false) {
    if (!model.feature || !model.hasDiff || typeof api.diff !== 'function') return;
    if (!force && diffState.open && diffState.head === model.feature.head && diffState.text) {
      return;
    }
    const targetHead = model.feature.head;
    const targetId = model.feature.id;
    diffState = { head: targetHead, open: true, loading: true, text: '', error: '' };
    renderPanel();
    try {
      const text = await api.diff(model.feature);
      if (!model.feature || model.feature.id !== targetId || model.feature.head !== targetHead) return;
      diffState = { head: targetHead, open: true, loading: false, text: text || '', error: '' };
    } catch (err) {
      if (!model.feature || model.feature.id !== targetId) return;
      diffState = { head: targetHead, open: true, loading: false, text: '', error: err?.message || String(err) };
    }
    renderPanel();
  }

  function renderTools() {
    const { c, feature, priority } = model;
    const curMode = effectiveMode();
    const canComposeNow = model.canCreate || model.canAdd;
    const composeBtnLabel = model.canAdd ? c.addReq : c.newTask;
    const branchChip = feature?.branch
      ? `<span class="ag-meta-chip" title="${esc(feature.id)} · ${esc(feature.branch)}">${icon('branch', 12)}${esc(feature.branch)} · ${esc(feature.id)}</span>`
      : '';

    tools.innerHTML = `
      <h1 class="ag-title">${esc(c.title)}</h1>
      <button type="button" class="ag-spot" data-tone="${priority.tone}" data-act="focus-priority" data-focus-key="spot">
        ${icon(priority.tone === 'warn' ? 'lock' : priority.tone === 'danger' ? 'danger' : priority.tone === 'run' ? 'run' : priority.tone === 'done' || priority.tone === 'ready' ? 'done' : 'wait', 14, priority.tone === 'run' ? 'ag-spin' : '')}
        <span>${esc(priority.text)}</span>
        ${icon('right', 12)}
      </button>
      ${branchChip}
      <div class="ag-tools-end">
        ${model.hasFeature ? `
          <div class="ag-seg" role="group" aria-label="${esc(c.graph)} / ${esc(c.list)}">
            <button type="button" data-act="mode-graph" data-focus-key="mode-graph" aria-pressed="${curMode === 'graph'}">${icon('graph', 14)}${esc(c.graph)}</button>
            <button type="button" data-act="mode-list" data-focus-key="mode-list" aria-pressed="${curMode === 'list'}">${icon('list', 14)}${esc(c.list)}</button>
          </div>
        ` : ''}
        ${canComposeNow ? `
          <button type="button" class="ag-tool-btn ${currentSel === 'compose' ? 'ag-tool-btn--accent' : ''}" data-act="open-compose" data-focus-key="open-compose" ${model.busy || submitting ? 'disabled' : ''}>
            ${icon('plus', 14)}${esc(composeBtnLabel)}
          </button>
        ` : ''}
        <button type="button" class="ag-tool-btn ag-tool-btn--icon" data-act="refresh" data-focus-key="refresh" title="${esc(c.refresh)}" aria-label="${esc(c.refresh)}" ${model.loading || model.busy ? 'disabled' : ''}>
          ${icon('refresh', 14, model.loading ? 'ag-spin' : '')}
        </button>
      </div>
    `;
  }

  function renderBanners() {
    const { c, error, approvals, feature } = model;
    const parts = [];

    if (error) {
      parts.push(`
        <div class="ag-banner ag-banner--danger" role="alert">
          <span class="ag-banner-icon">${icon('danger', 18)}</span>
          <div class="ag-banner-body">
            <div class="ag-banner-title">${esc(c.errorTitle)}</div>
            <div class="ag-banner-sub">${esc(error)}</div>
          </div>
          <div class="ag-banner-actions">
            <button type="button" class="ag-btn ag-btn--sm" data-act="refresh" ${model.loading ? 'disabled' : ''}>${esc(c.refresh)}</button>
            <button type="button" class="ag-btn ag-btn--sm" data-act="go-chat">${esc(c.goChat)}</button>
          </div>
        </div>
      `);
    }

    if (approvals.length > 0) {
      const first = approvals[0];
      parts.push(`
        <div class="ag-banner ag-banner--warn">
          <span class="ag-banner-icon">${icon('lock', 18)}</span>
          <div class="ag-banner-body">
            <div class="ag-banner-title">${esc(c.approvalBannerTitle(approvals.length))}</div>
            <div class="ag-banner-sub">${esc(first.name)}${first.reason ? ` · ${esc(first.reason)}` : ''}</div>
          </div>
          <div class="ag-banner-actions">
            <button type="button" class="ag-btn ag-btn--sm" data-sel="approval">${esc(c.inspect)}</button>
            <button type="button" class="ag-btn ag-btn--sm ag-btn--primary" data-act="open-approval" data-idx="0">${esc(c.openInChat)}</button>
          </div>
        </div>
      `);
    }

    if (feature && feature.status === 'stuck') {
      const firstLine = (feature.error || c.stuckBannerTitle).split('\n')[0];
      parts.push(`
        <div class="ag-banner ag-banner--danger">
          <span class="ag-banner-icon">${icon('danger', 18)}</span>
          <div class="ag-banner-body">
            <div class="ag-banner-title">${esc(c.stuckBannerTitle)}</div>
            <div class="ag-banner-sub">${esc(firstLine)}</div>
          </div>
          <div class="ag-banner-actions">
            <button type="button" class="ag-btn ag-btn--sm ag-btn--danger" data-sel="stuck">${esc(c.inspect)}</button>
          </div>
        </div>
      `);
    }

    banners.innerHTML = parts.join('');
  }

  function renderLeadNode(isList) {
    const { c, leadStatus, planned, requests, rounds, feature } = model;
    const tone = toneForStatus(leadStatus);
    const cls = tone === 'warn' ? 'ag-node--warn' : tone === 'danger' ? 'ag-node--danger' : '';
    const goalText = requests[0]?.goal || c.leadTitle;
    const subText = c.leadSummary(planned, requests.length, rounds);
    const body = `
      <div class="ag-agent-row">
        ${avatar('lead')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.lead[0])}</span>
          <span class="ag-agent-role">${esc(c.roles.lead[1])}</span>
        </div>
        ${isList ? '' : badgeHtml(leadStatus, c.status[leadStatus] || leadStatus)}
      </div>
      <div class="ag-node-main">
        <div class="ag-node-title">${esc(goalText)}</div>
        <div class="ag-node-bottom">
          ${icon('graph', 13)}
          <span class="ag-node-bottom-text">${esc(subText)}</span>
        </div>
      </div>
      ${isList ? badgeHtml(leadStatus, c.status[leadStatus] || leadStatus) : ''}
    `;
    return `<button type="button" class="ag-node ${cls}" data-node-id="lead" data-sel="lead" data-focus-key="node:lead" aria-pressed="${currentSel === 'lead'}" title="${esc(feature?.id || '')}">${body}</button>`;
  }

  function renderTodoNode(todo, isList) {
    const { c } = model;
    const tone = toneForStatus(todo.status);
    const roleLabel = c.taskRole(todo.stageKind, todo.parallel, todo.ordinal);
    const cls = tone === 'danger' ? 'ag-node--danger' : tone === 'warn' ? 'ag-node--warn' : '';
    const depText = todo.dependsOn.length ? c.dependsShort(todo.dependsOn) : c.parallel;
    const bottomCls = tone === 'danger' ? 'ag-node-bottom--danger' : '';

    return `
      <button type="button" class="ag-node ${cls}" data-node-id="${esc(todo.id)}" data-sel="${esc(todo.id)}" data-focus-key="node:${esc(todo.id)}" aria-pressed="${currentSel === todo.id}">
        <div class="ag-agent-row">
          ${taskEmblem(todo)}
          <div class="ag-agent-meta">
            <span class="ag-agent-name" title="${esc(todo.key)}">${esc(todo.key)}</span>
            <span class="ag-agent-role">${esc(roleLabel)}</span>
          </div>
          ${isList ? '' : badgeHtml(todo.status, c.status[todo.status] || todo.status)}
        </div>
        <div class="ag-node-main">
          <div class="ag-node-title">${esc(todo.goal)}</div>
          <div class="ag-node-bottom ${bottomCls}">
            ${isList ? `<span class="ag-key-tag">${esc(todo.key)}</span>` : icon('fork', 12)}
            <span class="ag-node-bottom-text">${esc(depText)}</span>
          </div>
        </div>
        ${isList ? badgeHtml(todo.status, c.status[todo.status] || todo.status) : ''}
      </button>
    `;
  }

  function renderChecksNode(isList) {
    const { c, checksStatus, totalTodos, doneTodos } = model;
    const tone = toneForStatus(checksStatus);
    const cls = tone === 'danger' ? 'ag-node--danger' : '';
    const desc =
      checksStatus === 'verifying'
        ? c.checksRunning
        : checksStatus === 'done'
          ? c.checksPassed
          : checksStatus === 'error' || checksStatus === 'stuck'
            ? c.checksFailed
            : c.checksWait;
    const progressMeter = totalTodos > 0 ? meterHtml(doneTodos, totalTodos, tone) : '';
    const progressLabel = totalTodos > 0 ? `${doneTodos}/${totalTodos}` : '';

    return `
      <button type="button" class="ag-node ${cls}" data-node-id="checks" data-sel="checks" data-focus-key="node:checks" aria-pressed="${currentSel === 'checks'}">
        <div class="ag-agent-row">
          ${avatar('checks')}
          <div class="ag-agent-meta">
            <span class="ag-agent-name">${esc(c.roles.checks[0])}</span>
            <span class="ag-agent-role">${esc(c.roles.checks[1])}</span>
          </div>
          ${isList ? '' : badgeHtml(checksStatus, c.status[checksStatus] || checksStatus)}
        </div>
        <div class="ag-node-main">
          <div class="ag-node-title">${esc(c.checksTitle)}</div>
          <div class="ag-node-bottom ${tone === 'danger' ? 'ag-node-bottom--danger' : ''}">
            ${progressMeter}
            <span class="ag-node-bottom-text">${esc(progressLabel ? `${progressLabel} · ${desc}` : desc)}</span>
          </div>
        </div>
        ${isList ? badgeHtml(checksStatus, c.status[checksStatus] || checksStatus) : ''}
      </button>
    `;
  }

  function renderReviewNode(isList) {
    const { c, reviewStatus, feature } = model;
    const tone = toneForStatus(reviewStatus);
    const cls =
      reviewStatus === 'ready'
        ? 'ag-node--ready'
        : tone === 'danger'
          ? 'ag-node--danger'
          : '';
    const desc =
      reviewStatus === 'ready'
        ? c.reviewReady
        : reviewStatus === 'landing'
          ? c.reviewLanding
          : reviewStatus === 'merged'
            ? c.reviewMerged((feature?.head || '').slice(0, 8))
            : reviewStatus === 'cancelled'
              ? c.reviewCancelled
              : c.reviewWait;

    return `
      <button type="button" class="ag-node ${cls}" data-node-id="review" data-sel="review" data-focus-key="node:review" aria-pressed="${currentSel === 'review'}">
        <div class="ag-agent-row">
          ${avatar('review')}
          <div class="ag-agent-meta">
            <span class="ag-agent-name">${esc(c.roles.review[0])}</span>
            <span class="ag-agent-role">${esc(c.roles.review[1])}</span>
          </div>
          ${isList ? '' : badgeHtml(reviewStatus, c.status[reviewStatus] || reviewStatus)}
        </div>
        <div class="ag-node-main">
          <div class="ag-node-title">${esc(c.reviewTitle)}</div>
          <div class="ag-node-bottom">
            ${icon('fork', 13)}
            <span class="ag-node-bottom-text">${esc(desc)}</span>
          </div>
        </div>
        ${isList ? badgeHtml(reviewStatus, c.status[reviewStatus] || reviewStatus) : ''}
      </button>
    `;
  }

  function renderCanvas() {
    const { c, hasFeature, loading, error, stages } = model;

    if (!hasFeature) {
      if (loading) {
        canvas.innerHTML = `
          <div class="ag-empty">
            <div class="ag-empty-head">
              ${avatar('lead')}
              <h2>${esc(c.loading)}</h2>
            </div>
          </div>
        `;
        return;
      }
      canvas.innerHTML = `
        <div class="ag-empty">
          <div class="ag-empty-head">
            ${avatar(error ? 'stuck' : 'lead')}
            <h2>${esc(error ? c.errorTitle : c.emptyTitle)}</h2>
          </div>
          <p>${esc(error ? c.errorHint : c.emptyDesc)}</p>
          ${error ? '' : `
            <div class="ag-empty-steps">
              ${c.emptySteps.map(([h, d]) => `<div class="ag-empty-step"><strong>${esc(h)}</strong><span>${esc(d)}</span></div>`).join('')}
            </div>
          `}
        </div>
      `;
      return;
    }

    const curMode = effectiveMode();
    if (curMode === 'list') {
      const blocks = [];
      blocks.push(renderLeadNode(true));
      for (const st of stages) {
        blocks.push(`
          <div class="ag-list-section-head">
            <span class="ag-stage-kind ${st.kind === 'explore' ? 'ag-stage-kind--explore' : ''}">${esc(c.stageKind[st.kind])}</span>
            <span>${esc(c.stageLabel(st.index))} · ${esc(st.name)}</span>
            <span class="ag-stage-count">${st.doneCount}/${st.totalCount}</span>
          </div>
        `);
        for (const t of st.todos) blocks.push(renderTodoNode(t, true));
      }
      blocks.push(`<div class="ag-list-section-head"><span>${esc(c.checksReviewGroup)}</span></div>`);
      blocks.push(renderChecksNode(true));
      blocks.push(renderReviewNode(true));
      canvas.innerHTML = `<div class="ag-list" aria-label="${esc(c.title)}">${blocks.join('')}</div>`;
      return;
    }

    // Graph mode: real left-to-right staged DAG with SVG wires
    const stageHtml = stages
      .map((st) => {
        const grpCls = st.isStuck ? 'ag-stage-group--stuck' : st.isActive ? 'ag-stage-group--active' : '';
        const colsHtml = st.columns
          .map((col) => `<div class="ag-col-stack">${col.map((t) => renderTodoNode(t, false)).join('')}</div>`)
          .join('');
        return `
          <div class="ag-stage-group ${grpCls}">
            <div class="ag-stage-head">
              <span class="ag-stage-kind ${st.kind === 'explore' ? 'ag-stage-kind--explore' : ''}">${esc(c.stageKind[st.kind])}</span>
              <span class="ag-stage-name" title="${esc(st.name)}">${esc(st.name)}</span>
              <span class="ag-stage-count">${st.doneCount}/${st.totalCount}</span>
            </div>
            <div class="ag-stage-cols">${colsHtml}</div>
          </div>
        `;
      })
      .join('');

    canvas.innerHTML = `
      <div class="ag-graph" aria-label="${esc(c.title)}">
        <svg class="ag-wires" aria-hidden="true"></svg>
        <div class="ag-col">${renderLeadNode(false)}</div>
        ${stageHtml}
        <div class="ag-col">${renderChecksNode(false)}</div>
        <div class="ag-col">${renderReviewNode(false)}</div>
      </div>
    `;
    scheduleWires();
  }

  function scheduleWires() {
    cancelAnimationFrame(wireRaf);
    wireRaf = requestAnimationFrame(drawWires);
  }

  function wireColor(st) {
    const tone = toneForStatus(st);
    if (tone === 'done' || tone === 'ready') return 'var(--ag-wire-done)';
    if (tone === 'run') return 'var(--ag-wire-run)';
    if (tone === 'warn') return 'var(--ag-wire-warn)';
    if (tone === 'danger') return 'var(--ag-wire-danger)';
    return 'var(--ag-wire-wait)';
  }

  function drawWires() {
    const graph = canvas.querySelector('.ag-graph');
    const svg = canvas.querySelector('.ag-wires');
    if (!graph || !svg || !model.active || effectiveMode() !== 'graph') return;
    const gRect = graph.getBoundingClientRect();
    if (!gRect.width || !gRect.height) return;

    const rects = new Map();
    for (const el of graph.querySelectorAll('[data-node-id]')) {
      const r = el.getBoundingClientRect();
      rects.set(el.dataset.nodeId, {
        left: r.left - gRect.left,
        right: r.right - gRect.left,
        cy: r.top + r.height / 2 - gRect.top
      });
    }

    const fragments = [];
    for (const edge of model.edges) {
      const color = wireColor(edge.status);
      const tone = toneForStatus(edge.status);
      const dashed = tone === 'wait' || tone === 'warn' || tone === 'danger';
      const dashAttr = dashed ? 'stroke-dasharray="4 4"' : '';

      if (edge.bus) {
        const fromPts = edge.fromIds.map((id) => rects.get(id)).filter(Boolean);
        const toPts = edge.toIds.map((id) => rects.get(id)).filter(Boolean);
        if (!fromPts.length || !toPts.length) continue;
        const maxRight = Math.max(...fromPts.map((p) => p.right));
        const minLeft = Math.min(...toPts.map((p) => p.left));
        const midX = (maxRight + minLeft) / 2;
        const allY = [...fromPts.map((p) => p.cy), ...toPts.map((p) => p.cy)];
        const minY = Math.min(...allY);
        const maxY = Math.max(...allY);
        const parts = [`<path d="M${midX} ${minY}V${maxY}" ${dashAttr}/>`];
        for (const p of fromPts) {
          parts.push(`<path d="M${p.right + 2} ${p.cy}H${midX}" ${dashAttr}/><circle cx="${p.right + 1}" cy="${p.cy}" r="3" fill="var(--ag-card)"/>`);
        }
        for (const p of toPts) {
          parts.push(`<path d="M${midX} ${p.cy}H${p.left - 5}" ${dashAttr}/><path d="M${p.left - 9} ${p.cy - 4}l5 4-5 4"/>`);
        }
        fragments.push(`<g stroke="${color}" stroke-width="1.65" fill="none" stroke-linecap="round" stroke-linejoin="round">${parts.join('')}</g>`);
        continue;
      }

      const a = rects.get(edge.from);
      const b = rects.get(edge.to);
      if (!a || !b) continue;
      const x = a.right + 2;
      const y = a.cy;
      const u = b.left - 5;
      const v = b.cy;
      const dx = u - x;
      if (dx <= 4) continue;
      const cx = x + dx / 2;
      let pathD;
      if (Math.abs(v - y) < 2) {
        pathD = `M${x} ${y}H${u}`;
      } else {
        const sign = Math.sign(v - y);
        const r = Math.min(12, Math.abs(v - y) / 2, dx / 2 - 4);
        pathD = `M${x} ${y}H${cx - r}q${r} 0 ${r} ${r * sign}V${v - sign * r}q0 ${sign * r} ${r} ${sign * r}H${u}`;
      }
      const alertMark =
        tone === 'danger' || tone === 'warn'
          ? `<g transform="translate(${cx} ${(y + v) / 2})"><circle r="10" fill="var(--ag-card)" stroke="${color}" stroke-width="1.5"/><path d="M0 -4v4.5M0 3.2v.3" stroke="${color}" stroke-width="1.8"/></g>`
          : '';
      fragments.push(
        `<g stroke="${color}" stroke-width="1.65" fill="none" stroke-linecap="round" stroke-linejoin="round">` +
          `<path d="${pathD}" ${dashAttr}/>` +
          `<circle cx="${a.right + 1}" cy="${y}" r="3" fill="var(--ag-card)"/>` +
          `<path d="M${u - 4} ${v - 4}l5 4-5 4"/>` +
          alertMark +
          `</g>`
      );
    }

    svg.setAttribute('width', String(Math.ceil(gRect.width)));
    svg.setAttribute('height', String(Math.ceil(gRect.height)));
    svg.innerHTML = fragments.join('');
  }

  function renderEvents() {
    const { c, feed, hasFeature, doneTodos, totalTodos } = model;
    const progressSub = hasFeature && totalTodos > 0 ? `${doneTodos}/${totalTodos}` : '';
    const rows = feed.length
      ? feed
          .map(
            (item, i) => `
          <button type="button" class="ag-feed" data-sel="${esc(item.sel)}" data-focus-key="feed:${i}">
            <span class="ag-feed-dot" data-tone="${item.tone}"></span>
            <span class="ag-feed-who">${esc(item.who)}</span>
            <span class="ag-feed-text">${esc(item.text)}</span>
            <span class="ag-feed-arrow">${icon('right', 13)}</span>
          </button>
        `
          )
          .join('')
      : `<div class="ag-hint">${esc(c.eventsEmpty)}</div>`;

    events.innerHTML = `
      <div class="ag-events-head">
        <h3>${esc(c.eventsTitle)}</h3>
        ${progressSub ? `<span class="ag-events-sub">${esc(progressSub)}</span>` : ''}
      </div>
      <div class="ag-feed-list">${rows}</div>
    `;
  }

  function renderDiffSection() {
    const { c, hasDiff, feature } = model;
    if (!hasDiff || !feature) return '';

    const statBlock = feature.stat
      ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.diffStat)}</span></div><pre class="ag-well">${esc(feature.stat)}</pre></div>`
      : '';

    let diffBlock = '';
    if (diffState.open) {
      let body = '';
      if (diffState.loading) {
        body = `<div class="ag-diff-line">${esc(c.panel.loadingDiff)}</div>`;
      } else if (diffState.error) {
        body = `<div class="ag-diff-line ag-diff-line--del">${esc(diffState.error)}</div>`;
      } else if (!diffState.text) {
        body = `<div class="ag-diff-line">${esc(c.panel.noDiff)}</div>`;
      } else {
        body = formatDiffHtml(diffState.text);
      }
      diffBlock = `
        <div class="ag-diff-box">
          <div class="ag-diff-head">
            ${icon('file', 14)}
            <span>${esc(c.panel.diffFull)}</span>
            <button type="button" class="ag-btn ag-btn--sm" style="margin-left:auto" data-act="reload-diff" ${diffState.loading ? 'disabled' : ''}>${esc(c.panel.reloadDiff)}</button>
          </div>
          <div class="ag-diff-body">${body}</div>
        </div>
      `;
    } else if (typeof api.diff === 'function') {
      diffBlock = `
        <div>
          <button type="button" class="ag-btn ag-btn--sm" data-act="load-diff">${icon('eye', 14)}${esc(c.panel.loadDiff)}</button>
        </div>
      `;
    }

    return statBlock + diffBlock;
  }

  function renderCancelBlock() {
    const { c, canCancel, feature, busy } = model;
    if (!canCancel || !feature) return '';
    if (!confirmingCancel) return '';
    return `
      <div class="ag-confirm-box" role="alertdialog" aria-label="${esc(c.panel.cancelCta)}">
        <div class="ag-confirm-text">${esc(c.panel.confirmCancelText(feature.id))}</div>
        <div class="ag-confirm-actions">
          <button type="button" class="ag-btn ag-btn--sm ag-btn--danger" data-act="confirm-cancel" data-focus-key="confirm-cancel" ${busy || submitting ? 'disabled' : ''}>${esc(c.panel.confirmCancelBtn)}</button>
          <button type="button" class="ag-btn ag-btn--sm" data-act="abort-cancel" data-focus-key="abort-cancel" ${busy || submitting ? 'disabled' : ''}>${esc(c.panel.keepRunningBtn)}</button>
        </div>
      </div>
    `;
  }

  function renderPanelBottom() {
    const { c, feature, busy, canCancel, canAdd, canCreate, approvals } = model;
    const disabled = busy || submitting ? 'disabled' : '';
    let explain = '';
    let actionsHtml = '';

    if (currentSel === 'compose') {
      const editable = canCreate || canAdd;
      const cmd = editable ? buildFeatureCommand(model, goalInput.value, criteriaInput.value) : '';
      explain = canAdd ? c.compose.explainAdd : c.compose.explainNew;
      actionsHtml = `
        ${model.hasFeature ? `<button type="button" class="ag-btn" data-act="close-compose" ${disabled}>${esc(c.compose.back)}</button>` : ''}
        ${editable ? `<button type="button" class="ag-btn ag-btn--primary" data-act="submit-compose" ${disabled || (!cmd ? 'disabled' : '')}>${icon('play', 14)}${esc(canAdd ? c.compose.submitAdd : c.compose.submitNew)}</button>` : ''}
      `;
    } else if (currentSel === 'approval') {
      explain = c.panel.explainApproval;
      actionsHtml = `
        <button type="button" class="ag-btn" data-act="go-chat">${icon('chat', 14)}${esc(c.goChat)}</button>
        ${approvals.length ? `<button type="button" class="ag-btn ag-btn--primary" data-act="open-approval" data-idx="0">${icon('lock', 14)}${esc(c.panel.openApprovalCta)}</button>` : ''}
      `;
    } else if (currentSel === 'stuck' && feature) {
      explain = feature.confirmation ? c.panel.explainStuckConfirm : c.panel.explainStuckHard;
      actionsHtml = `
        ${canCancel && !confirmingCancel ? `<button type="button" class="ag-btn ag-btn--danger" data-act="ask-cancel" ${disabled}>${esc(c.panel.cancelCta)}</button>` : ''}
        ${feature.confirmation ? `<button type="button" class="ag-btn ag-btn--primary" data-act="resume-feature" ${disabled}>${icon('play', 14)}${esc(c.panel.resumeCta)}</button>` : ''}
      `;
    } else if (currentSel === 'review' && feature) {
      if (feature.status === 'ready') {
        explain = c.panel.explainReviewReady;
        actionsHtml = `
          ${api.canPreview ? `<button type="button" class="ag-btn" data-act="go-preview">${icon('eye', 14)}${esc(c.goPreview)}</button>` : ''}
          ${canAdd ? `<button type="button" class="ag-btn" data-act="open-compose" ${disabled}>${esc(c.addReq)}</button>` : ''}
          <button type="button" class="ag-btn ag-btn--primary" data-act="go-review">${icon('arrow', 14)}${esc(c.panel.openReviewCta)}</button>
        `;
      } else if (['merged', 'cancelled'].includes(feature.status)) {
        explain = c.panel.explainReviewDone;
        actionsHtml = `
          <button type="button" class="ag-btn" data-act="go-chat">${esc(c.goChat)}</button>
          <button type="button" class="ag-btn ag-btn--primary" data-act="open-compose">${icon('plus', 14)}${esc(c.newTask)}</button>
        `;
      } else {
        explain = c.panel.explainReviewWait;
        actionsHtml = `
          ${canCancel && !confirmingCancel ? `<button type="button" class="ag-btn ag-btn--danger" data-act="ask-cancel" ${disabled}>${esc(c.panel.cancelCta)}</button>` : ''}
          ${model.priority.sel !== 'review' ? `<button type="button" class="ag-btn ag-btn--primary" data-act="focus-priority">${esc(model.priority.text)}</button>` : ''}
        `;
      }
    } else if (currentSel === 'checks' && feature) {
      explain = c.panel.explainChecks;
      actionsHtml = `
        ${canCancel && !confirmingCancel ? `<button type="button" class="ag-btn ag-btn--danger" data-act="ask-cancel" ${disabled}>${esc(c.panel.cancelCta)}</button>` : ''}
        ${feature.status === 'ready' ? `<button type="button" class="ag-btn ag-btn--primary" data-act="go-review">${icon('arrow', 14)}${esc(c.panel.openReviewCta)}</button>` : ''}
        ${feature.status === 'stuck' ? `<button type="button" class="ag-btn ag-btn--primary" data-sel="stuck">${esc(c.inspect)}</button>` : ''}
      `;
    } else if (currentSel.startsWith('todo:') && model.todoIndex.has(currentSel)) {
      const todo = model.todoIndex.get(currentSel);
      const st = model.stages[todo.stageIdx];
      explain = c.panel.explainTodo(st.doneCount, st.totalCount);
      actionsHtml = `
        ${canAdd ? `<button type="button" class="ag-btn" data-act="open-compose" ${disabled}>${icon('plus', 14)}${esc(c.addReq)}</button>` : ''}
        ${feature?.status === 'ready' ? `<button type="button" class="ag-btn ag-btn--primary" data-act="go-review">${icon('arrow', 14)}${esc(c.panel.openReviewCta)}</button>` : `<button type="button" class="ag-btn" data-sel="checks">${esc(c.roles.checks[0])}</button>`}
      `;
    } else {
      // Lead view
      explain = c.panel.explainLead;
      actionsHtml = `
        ${canCancel && !confirmingCancel ? `<button type="button" class="ag-btn ag-btn--danger" data-act="ask-cancel" ${disabled}>${esc(c.panel.cancelCta)}</button>` : ''}
        ${canAdd ? `<button type="button" class="ag-btn ag-btn--primary" data-act="open-compose" ${disabled}>${icon('plus', 14)}${esc(c.addReq)}</button>` : ''}
        ${canCreate ? `<button type="button" class="ag-btn ag-btn--primary" data-act="open-compose" ${disabled}>${icon('plus', 14)}${esc(c.newTask)}</button>` : ''}
      `;
    }

    panelBottom.innerHTML = `
      ${renderCancelBlock()}
      ${explain ? `<p class="ag-explain">${icon('shield', 15)}<span>${esc(explain)}</span></p>` : ''}
      ${actionsHtml.trim() ? `<div class="ag-actions">${actionsHtml}</div>` : ''}
    `;
  }

  function renderPanel() {
    const { c, feature, approvals, requests, planned, rounds, stages } = model;

    if (currentSel === 'compose') {
      const role = model.canAdd ? c.roles.lead : c.roles.compose;
      panelHead.innerHTML = `
        ${avatar('lead')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(role[0])}</span>
          <span class="ag-agent-role">${esc(role[1])}</span>
        </div>
        ${model.hasFeature ? badgeHtml(feature.status, c.status[feature.status] || feature.status) : ''}
      `;
      panelContent.hidden = true;
      composeBox.hidden = false;
      updateComposeFields();
      renderPanelBottom();
      return;
    }

    composeBox.hidden = true;
    panelContent.hidden = false;

    if (currentSel === 'approval') {
      panelHead.innerHTML = `
        ${avatar('approval')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.approval[0])}</span>
          <span class="ag-agent-role">${esc(c.roles.approval[1])}</span>
        </div>
        ${approvals.length ? badgeHtml('warn', c.approvalsSpot(approvals.length), true) : ''}
      `;
      const cards = approvals.length
        ? approvals
            .map(
              (a, i) => `
          <div class="ag-approval-card">
            <div class="ag-approval-head">${icon('lock', 15)}<span>${esc(a.name)}</span></div>
            <div class="ag-approval-reason">${esc(a.reason || c.panel.approvalReasonFallback)}</div>
            <div>
              <button type="button" class="ag-btn ag-btn--sm ag-btn--primary" data-act="open-approval" data-idx="${i}">${icon('chat', 13)}${esc(c.openInChat)}</button>
            </div>
          </div>
        `
            )
            .join('')
        : `<p class="ag-hint">${esc(c.panel.approvalEmpty)}</p>`;

      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(c.approvalBannerTitle(approvals.length))}</h2>
          <p>${esc(c.approvalBannerSub)}</p>
        </div>
        ${cards}
      `;
      renderPanelBottom();
      return;
    }

    if (currentSel === 'stuck' && feature) {
      panelHead.innerHTML = `
        ${avatar('stuck')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.stuck[0])}</span>
          <span class="ag-agent-role">${esc(c.roles.stuck[1])}</span>
        </div>
        ${badgeHtml('stuck', c.status.stuck)}
      `;
      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(c.stuckBannerTitle)}</h2>
          <p>${esc(feature.confirmation ? c.panel.explainStuckConfirm : c.panel.explainStuckHard)}</p>
        </div>
        ${feature.error ? `<pre class="ag-well ag-well--danger">${esc(feature.error)}</pre>` : ''}
        ${feature.confirmation ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.confirmCode)}</span></div><div class="ag-code-pill">${esc(feature.confirmation)}</div></div>` : ''}
        ${renderDiffSection()}
      `;
      renderPanelBottom();
      return;
    }

    if (currentSel.startsWith('todo:') && model.todoIndex.has(currentSel)) {
      const todo = model.todoIndex.get(currentSel);
      const st = stages[todo.stageIdx];
      const roleLabel = c.taskRole(todo.stageKind, todo.parallel, todo.ordinal);
      panelHead.innerHTML = `
        ${taskEmblem(todo)}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(todo.key)}</span>
          <span class="ag-agent-role">${esc(st.name)} · ${esc(roleLabel)}</span>
        </div>
        ${badgeHtml(todo.status, c.status[todo.status] || todo.status)}
      `;

      const upRows = todo.dependsOn
        .map((key) => st.byKey.get(key))
        .filter(Boolean)
        .map(
          (dep) => `
          <button type="button" class="ag-dep-row" data-sel="${esc(dep.id)}">
            ${taskEmblem(dep)}
            <div class="ag-dep-text">
              <span class="ag-dep-title">${esc(dep.goal)}</span>
              <span class="ag-dep-sub">${esc(dep.key)} · ${esc(c.taskRole(dep.stageKind, dep.parallel, dep.ordinal))}</span>
            </div>
            ${badgeHtml(dep.status, c.status[dep.status] || dep.status)}
            ${icon('right', 13)}
          </button>
        `
        )
        .join('');

      const downRows = todo.dependents
        .map((key) => st.byKey.get(key))
        .filter(Boolean)
        .map(
          (next) => `
          <button type="button" class="ag-dep-row" data-sel="${esc(next.id)}">
            ${taskEmblem(next)}
            <div class="ag-dep-text">
              <span class="ag-dep-title">${esc(next.goal)}</span>
              <span class="ag-dep-sub">${esc(next.key)} · ${esc(c.taskRole(next.stageKind, next.parallel, next.ordinal))}</span>
            </div>
            ${badgeHtml(next.status, c.status[next.status] || next.status)}
            ${icon('right', 13)}
          </button>
        `
        )
        .join('');

      const findingsHtml = st.findings.length
        ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.findings)}</span><span>${st.findings.length}</span></div>${st.findings.map((f) => `<pre class="ag-well">${esc(f)}</pre>`).join('')}</div>`
        : '';

      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(todo.goal)}</h2>
          <p>${esc(c.panel.todoStatusExplain[todo.status] || '')}</p>
        </div>
        <div class="ag-section">
          <div class="ag-section-title"><span>${esc(c.panel.upstream)}</span><span>${todo.dependsOn.length}</span></div>
          ${upRows ? `<div class="ag-card-box">${upRows}</div>` : `<div class="ag-hint">${esc(c.panel.noDeps)}</div>`}
        </div>
        ${downRows ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.downstream)}</span><span>${todo.dependents.length}</span></div><div class="ag-card-box">${downRows}</div></div>` : ''}
        ${findingsHtml}
      `;
      renderPanelBottom();
      return;
    }

    if (currentSel === 'checks' && feature) {
      const { checksStatus, doneTodos, totalTodos } = model;
      const tone = toneForStatus(checksStatus);
      const desc =
        checksStatus === 'verifying'
          ? c.checksRunning
          : checksStatus === 'done'
            ? c.checksPassed
            : checksStatus === 'error' || checksStatus === 'stuck'
              ? c.checksFailed
              : c.checksWait;

      panelHead.innerHTML = `
        ${avatar('checks')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.checks[0])}</span>
          <span class="ag-agent-role">${esc(c.roles.checks[1])}</span>
        </div>
        ${badgeHtml(checksStatus, c.status[checksStatus] || checksStatus)}
      `;

      const stageRows = stages
        .map(
          (st) => `
        <button type="button" class="ag-dep-row" data-sel="${esc(st.todos[0]?.id || 'lead')}">
          ${avatar(st.kind)}
          <div class="ag-dep-text">
            <span class="ag-dep-title">${esc(st.name)}</span>
            <span class="ag-dep-sub">${st.doneCount}/${st.totalCount}</span>
          </div>
          ${badgeHtml(st.doneCount === st.totalCount ? 'done' : st.isActive ? 'running' : 'wait', `${st.doneCount}/${st.totalCount}`)}
          ${icon('right', 13)}
        </button>
      `
        )
        .join('');

      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(c.checksTitle)}</h2>
          <p>${esc(desc)}</p>
        </div>
        ${totalTodos > 0 ? `<div class="ag-agent-row">${meterHtml(doneTodos, totalTodos, tone)}<strong>${doneTodos}/${totalTodos}</strong></div>` : ''}
        ${feature.checks?.output ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.checkOutput)}</span></div><pre class="ag-well ${feature.checks.ok ? '' : 'ag-well--danger'}">${esc(feature.checks.output)}</pre></div>` : ''}
        ${stageRows ? `<div class="ag-section"><div class="ag-section-title"><span>${esc(c.panel.waitingFor)}</span></div><div class="ag-card-box">${stageRows}</div></div>` : ''}
      `;
      renderPanelBottom();
      return;
    }

    if (currentSel === 'review' && feature) {
      const { reviewStatus } = model;
      const desc =
        reviewStatus === 'ready'
          ? c.reviewReady
          : reviewStatus === 'landing'
            ? c.reviewLanding
            : reviewStatus === 'merged'
              ? c.reviewMerged((feature.head || '').slice(0, 8))
              : reviewStatus === 'cancelled'
                ? c.reviewCancelled
                : c.reviewWait;

      panelHead.innerHTML = `
        ${avatar('review')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.review[0])}</span>
          <span class="ag-agent-role">${esc(c.roles.review[1])}</span>
        </div>
        ${badgeHtml(reviewStatus, c.status[reviewStatus] || reviewStatus)}
      `;

      const metaRows = [
        feature.branch ? `<span class="ag-code-pill">${icon('branch', 12)}${esc(c.panel.branchInfo)}: ${esc(feature.branch)}</span>` : '',
        feature.card ? `<span class="ag-code-pill">${esc(c.panel.reviewCardId)}: ${esc(feature.card)}</span>` : ''
      ]
        .filter(Boolean)
        .join(' ');

      const prereqRows = [
        ...stages.map(
          (st) => `
          <button type="button" class="ag-dep-row" data-sel="${esc(st.todos[0]?.id || 'lead')}">
            ${avatar(st.kind)}
            <div class="ag-dep-text">
              <span class="ag-dep-title">${esc(st.name)}</span>
              <span class="ag-dep-sub">${st.doneCount}/${st.totalCount}</span>
            </div>
            ${badgeHtml(st.doneCount === st.totalCount ? 'done' : st.isActive ? 'running' : 'wait', `${st.doneCount}/${st.totalCount}`)}
            ${icon('right', 13)}
          </button>
        `
        ),
        `
          <button type="button" class="ag-dep-row" data-sel="checks">
            ${avatar('checks')}
            <div class="ag-dep-text">
              <span class="ag-dep-title">${esc(c.checksTitle)}</span>
              <span class="ag-dep-sub">${esc(c.status[model.checksStatus] || model.checksStatus)}</span>
            </div>
            ${badgeHtml(model.checksStatus, c.status[model.checksStatus] || model.checksStatus)}
            ${icon('right', 13)}
          </button>
        `
      ].join('');

      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(c.reviewTitle)}</h2>
          <p>${esc(desc)}</p>
        </div>
        ${metaRows ? `<div class="ag-actions">${metaRows}</div>` : ''}
        ${renderDiffSection()}
        <div class="ag-section">
          <div class="ag-section-title"><span>${esc(c.panel.waitingFor)}</span></div>
          <div class="ag-card-box">${prereqRows}</div>
        </div>
      `;
      renderPanelBottom();
      return;
    }

    // Default: Lead / Feature Overview
    if (feature) {
      panelHead.innerHTML = `
        ${avatar('lead')}
        <div class="ag-agent-meta">
          <span class="ag-agent-name">${esc(c.roles.lead[0])} · ${esc(feature.id)}</span>
          <span class="ag-agent-role">${esc(c.panel.roundsInfo(rounds))} · ${esc(feature.branch || '')}</span>
        </div>
        ${badgeHtml(model.leadStatus, c.status[model.leadStatus] || model.leadStatus)}
      `;
      const reqItems = requests
        .map((r, i) => {
          const criteria = Array.isArray(r.acceptance) ? r.acceptance : [];
          const list = criteria.length
            ? `<ol class="ag-criteria-list">${criteria.map((x) => `<li>${esc(x)}</li>`).join('')}</ol>`
            : `<span class="ag-hint">${esc(c.panel.workspaceChecks)}</span>`;
          return `
            <div class="ag-req-item">
              <div class="ag-req-goal">
                <span>${esc(r.goal)}</span>
                ${badgeHtml(i < planned ? 'done' : 'warn', i < planned ? c.panel.planned : c.panel.pendingPlan)}
              </div>
              ${list}
            </div>
          `;
        })
        .join('');

      panelContent.innerHTML = `
        <div class="ag-intro">
          <h2 tabindex="-1">${esc(requests[0]?.goal || c.leadTitle)}</h2>
          <p>${esc(c.leadSummary(planned, requests.length, rounds))}</p>
        </div>
        <div class="ag-section">
          <div class="ag-section-title"><span>${esc(c.panel.requests)}</span><span>${requests.length}</span></div>
          <div class="ag-card-box">${reqItems}</div>
        </div>
        ${renderDiffSection()}
      `;
      renderPanelBottom();
    }
  }

  function renderAll(force = false) {
    model = buildModel(state);
    currentSel = resolveSelection(model);

    const sig = JSON.stringify({
      id: model.feature?.id || null,
      status: model.feature?.status || null,
      head: model.feature?.head || null,
      planned: model.planned,
      rounds: model.rounds,
      reqLen: model.requests.length,
      stages: model.stages.map((s) => [s.name, s.doneCount, s.totalCount, s.isActive, s.findings.length, s.todos.map((t) => [t.key, t.status])]),
      checksOk: model.feature?.checks?.ok ?? null,
      checksLen: model.feature?.checks?.output?.length ?? 0,
      card: model.feature?.card || null,
      err: model.error,
      fErr: model.feature?.error || null,
      conf: model.feature?.confirmation || null,
      statLen: model.feature?.stat?.length ?? 0,
      loading: model.loading,
      busy: model.busy,
      submitting,
      en: model.english,
      approvals: model.approvals.map((a) => [a.name, a.reason]),
      sel: currentSel,
      mode: effectiveMode(),
      confirmingCancel,
      diffOpen: diffState.open,
      diffLoading: diffState.loading,
      diffErr: diffState.error,
      diffLen: diffState.text.length
    });

    if (!force && sig === lastRenderSig) {
      if (model.active) scheduleWires();
      return;
    }
    lastRenderSig = sig;

    // Preserve scroll positions and focus outside persistent compose inputs
    const activeEl = document.activeElement;
    const inCompose = activeEl && composeBox.contains(activeEl);
    const focusKey = !inCompose && activeEl && root.contains(activeEl) ? activeEl.dataset?.focusKey : null;
    const savedLayoutY = layout.scrollTop;
    const savedCanvasX = canvas.scrollLeft;
    const savedCanvasY = canvas.scrollTop;
    const savedPanelY = panelScroll.scrollTop;
    const savedEventsY = events.scrollTop;
    const oldDiffBody = panelContent.querySelector('.ag-diff-body');
    const savedDiffY = oldDiffBody ? oldDiffBody.scrollTop : 0;

    renderTools();
    renderBanners();
    renderCanvas();
    renderEvents();
    renderPanel();

    // Restore scroll positions
    layout.scrollTop = savedLayoutY;
    canvas.scrollLeft = savedCanvasX;
    canvas.scrollTop = savedCanvasY;
    panelScroll.scrollTop = savedPanelY;
    events.scrollTop = savedEventsY;
    const newDiffBody = panelContent.querySelector('.ag-diff-body');
    if (newDiffBody && savedDiffY) newDiffBody.scrollTop = savedDiffY;

    // Restore focus if needed
    if (focusKey && (!document.activeElement || document.activeElement === document.body)) {
      const next = root.querySelector(`[data-focus-key="${CSS.escape(focusKey)}"]`);
      next?.focus({ preventScroll: true });
    }

    srStatus.textContent = model.priority.text;
  }

  function scrollSelectedNodeIntoView(sel) {
    if (!sel || !model.active) return;
    const node = canvas.querySelector(`[data-node-id="${CSS.escape(sel)}"]`);
    if (node) {
      node.scrollIntoView({ behavior: 'auto', inline: 'nearest', block: 'nearest' });
    }
  }

  function selectTarget(sel, focusHeading = false) {
    userSelected = sel;
    confirmingCancel = false;
    localFormError = '';
    renderAll(true);
    if (window.innerWidth > 920) {
      scrollSelectedNodeIntoView(sel);
    }
    if (focusHeading) {
      if (sel === 'compose') {
        goalInput.focus({ preventScroll: true });
      } else {
        const h2 = panelContent.querySelector('h2');
        h2?.focus({ preventScroll: true });
      }
      if (window.innerWidth <= 920) {
        panel.scrollIntoView({ behavior: 'auto', block: 'nearest' });
      }
    }
  }

  // Event delegation on root
  root.addEventListener('click', (e) => {
    const selBtn = e.target.closest('[data-sel]');
    if (selBtn && root.contains(selBtn)) {
      const target = selBtn.dataset.sel;
      if (target) selectTarget(target, true);
      return;
    }

    const actBtn = e.target.closest('[data-act]');
    if (!actBtn || !root.contains(actBtn)) return;
    const act = actBtn.dataset.act;

    switch (act) {
      case 'mode-graph':
        mode = 'graph';
        renderAll(true);
        break;
      case 'mode-list':
        mode = 'list';
        renderAll(true);
        break;
      case 'open-compose':
        selectTarget('compose', true);
        break;
      case 'close-compose':
        userSelected = null;
        localFormError = '';
        renderAll(true);
        break;
      case 'submit-compose':
        void submitCompose();
        break;
      case 'refresh':
        api.refresh?.();
        break;
      case 'go-chat':
        api.go?.('chat');
        break;
      case 'go-review':
        api.go?.('review');
        break;
      case 'go-preview':
        if (api.canPreview) api.go?.('preview');
        break;
      case 'focus-priority':
        selectTarget(model.priority.sel, true);
        break;
      case 'open-approval': {
        const idx = Number(actBtn.dataset.idx || 0);
        const item = model.approvals[idx];
        if (item && typeof item.open === 'function') item.open();
        else api.go?.('chat');
        break;
      }
      case 'resume-feature':
        if (model.feature?.id && model.feature?.confirmation) {
          void runCommand(`/feature resume ${model.feature.id} ${model.feature.confirmation}`);
        }
        break;
      case 'ask-cancel':
        confirmingCancel = true;
        renderPanelBottom();
        panelBottom.querySelector('[data-act="confirm-cancel"]')?.focus({ preventScroll: true });
        break;
      case 'abort-cancel':
        confirmingCancel = false;
        renderPanelBottom();
        break;
      case 'confirm-cancel':
        if (model.feature?.id) {
          void runCommand(`/feature cancel ${model.feature.id}`);
        }
        break;
      case 'load-diff':
        void loadDiff(false);
        break;
      case 'reload-diff':
        void loadDiff(true);
        break;
    }
  });

  // Live compose input updates without re-rendering DOM
  const onDraftInput = () => {
    localFormError = '';
    updateComposeFields();
  };
  goalInput.addEventListener('input', onDraftInput);
  criteriaInput.addEventListener('input', onDraftInput);

  composeBox.addEventListener('keydown', (e) => {
    if (e.isComposing) return;
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      e.preventDefault();
      void submitCompose();
    } else if (e.key === 'Escape' && model.hasFeature) {
      e.preventDefault();
      userSelected = null;
      renderAll(true);
    }
  });

  root.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && confirmingCancel) {
      e.preventDefault();
      confirmingCancel = false;
      renderPanelBottom();
    }
  });

  // Keep SVG wires crisp on resize, viewport breakpoint switch, and font load
  if (typeof ResizeObserver !== 'undefined') {
    const ro = new ResizeObserver(() => {
      if (model.active && effectiveMode() === 'graph') scheduleWires();
    });
    ro.observe(canvas);
  }
  if (narrowMedia) {
    const onBp = () => renderAll(true);
    if (narrowMedia.addEventListener) narrowMedia.addEventListener('change', onBp);
    else if (narrowMedia.addListener) narrowMedia.addListener(onBp);
  }
  if (document.fonts?.ready) {
    document.fonts.ready.then(() => {
      if (model.active) scheduleWires();
    });
  }

  // Initial paint
  renderAll(true);

  return function update(next = {}) {
    const prevActive = state.active;
    state = {
      feature: next.feature ?? null,
      loading: Boolean(next.loading),
      error: typeof next.error === 'string' ? next.error : '',
      busy: Boolean(next.busy),
      english: Boolean(next.english),
      active: Boolean(next.active),
      approvals: Array.isArray(next.approvals) ? next.approvals : [],
      comparison: next.comparison ?? null
    };

    const nextId = state.feature?.id || null;
    const nextHead = state.feature?.head || null;

    if (nextId !== lastFeatureId) {
      lastFeatureId = nextId;
      lastFeatureHead = nextHead;
      if (userSelected && userSelected !== 'compose' && userSelected !== 'approval') {
        userSelected = null;
      }
      confirmingCancel = false;
      diffState = { head: '', open: false, loading: false, text: '', error: '' };
    } else if (nextHead !== lastFeatureHead) {
      lastFeatureHead = nextHead;
      if (diffState.open) {
        diffState = { head: '', open: false, loading: false, text: '', error: '' };
      }
    }

    if (state.feature && ['merged', 'cancelled'].includes(state.feature.status)) {
      confirmingCancel = false;
    }

    const prevSel = currentSel;
    renderAll(false);
    if (!userSelected && currentSel !== prevSel) {
      scrollSelectedNodeIntoView(currentSel);
    }

    if (!prevActive && state.active) {
      scheduleWires();
    }
  };
}
