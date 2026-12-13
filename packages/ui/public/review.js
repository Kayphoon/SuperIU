/* ==========================================================================
   SuperIU · View D (Change Review)
   Export: mountReview(root, api) -> update(state)
   Native DOM, zero demo data, full ZH/EN & light/dark & narrow support.
   ========================================================================== */

const MAX_INLINE_DIFF_LINES = 1500;

const ICONS = {
  chat: '<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3h11A2.5 2.5 0 0 1 20 5.5v7a2.5 2.5 0 0 1-2.5 2.5H10l-4.5 3.5V15H6.5A2.5 2.5 0 0 1 4 12.5v-7Z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/>',
  agents: '<circle cx="8" cy="7" r="2.5" fill="none" stroke="currentColor" stroke-width="1.7"/><circle cx="16.5" cy="7" r="2.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M3.5 18c.5-2.8 2.4-4.2 4.5-4.2s4 1.4 4.5 4.2M13.5 18c.4-2.1 1.7-3.3 3.3-3.3 1.7 0 3 1.2 3.4 3.3" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
  preview: '<rect x="3" y="4.5" width="18" height="14" rx="2.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M3 8.5h18" stroke="currentColor" stroke-width="1.7"/>',
  inbox: '<path d="M4 13h4.2l1.6 2.5h4.4L15.8 13H20M5.5 5h13L20 13v5a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 18v-5L5.5 5Z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/>',
  compare: '<rect x="3" y="4.5" width="18" height="15" rx="2" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M12 4.5v15" stroke="currentColor" stroke-width="1.7"/>',
  slide: '<path d="M8 7l-4 5 4 5M16 7l4 5-4 5M5 12h14" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
  code: '<path d="M8.5 8 4 12l4.5 4M15.5 8 20 12l-4.5 4M13.5 5.5 10.5 18.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
  test: '<path d="M9.5 3.5h5M10.5 3.5v5.3L6 17.5a2 2 0 0 0 1.7 3h8.6a2 2 0 0 0 1.7-3l-4.5-8.7V3.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/><path d="M8 15h8" stroke="currentColor" stroke-width="1.7"/>',
  pass: '<circle cx="12" cy="12" r="8.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M8.5 12.2 10.8 14.5 15.6 9.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
  warn: '<circle cx="12" cy="12" r="8.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M12 8v4.5M12 15.8v.4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>',
  clock: '<circle cx="12" cy="12" r="8.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M12 7.5V12l3 2" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
  spin: '<path d="M12 3.5a8.5 8.5 0 1 0 8.5 8.5" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>',
  check: '<path d="M5 12.5 9.5 17 19 7.5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>',
  edit: '<path d="M15.5 4.5 19.5 8.5 8.5 19.5H4.5v-4L15.5 4.5Z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/>',
  back: '<path d="M9 14 4 9l5-5M4 9h10.5a5.5 5.5 0 0 1 0 11H12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
  send: '<path d="M12 19V5M6 11l6-6 6 6" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>',
  file: '<path d="M6.5 3.5h7l4 4v13h-11v-17Z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="M13.5 3.5v4h4" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/>',
  branch: '<circle cx="7" cy="6" r="2.2" fill="none" stroke="currentColor" stroke-width="1.7"/><circle cx="7" cy="18" r="2.2" fill="none" stroke="currentColor" stroke-width="1.7"/><circle cx="17" cy="9" r="2.2" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M7 8.2v7.6M17 11.2c0 3.2-2.5 4.3-10 4.3" fill="none" stroke="currentColor" stroke-width="1.7"/>',
  prev: '<path d="M14.5 6.5 9 12l5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
  next: '<path d="M9.5 6.5 15 12l-5.5 5.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
  right: '<path d="M5 12h14M13 6l6 6-6 6" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
  close: '<path d="M6 6l12 12M18 6 6 18" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
  refresh: '<path d="M19 12a7 7 0 1 1-2-4.9M19 4v4h-4" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
  shield: '<path d="M12 3.5 5 6.5v5.5c0 4.2 3 7.2 7 8.5 4-1.3 7-4.3 7-8.5V6.5l-7-3Z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="M12 8.5v4M12 15.2v.4" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
};

function icon(name, cls = '') {
  const path = ICONS[name] || '';
  return `<svg class="rv-ico${cls ? ' ' + cls : ''}" viewBox="0 0 24 24" aria-hidden="true">${path}</svg>`;
}

function esc(value) {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function isSafeImageSrc(src) {
  if (typeof src !== 'string') return false;
  return /^data:image\/(?:png|jpeg|jpg|webp|gif)(?:;[^,]*)?,/i.test(src) || /^blob:/i.test(src);
}

function parseStat(statText) {
  if (typeof statText !== 'string' || !statText.trim()) {
    return { files: [], summary: '' };
  }
  const lines = statText.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
  const files = [];
  let summary = '';
  for (const line of lines) {
    const idx = line.indexOf('|');
    if (idx > 0) {
      const path = line.slice(0, idx).trim();
      const rest = line.slice(idx + 1).trim();
      const binary = /\bBin\b/i.test(rest);
      const countMatch = /^(\d+)/.exec(rest);
      files.push({
        path,
        changes: countMatch ? Number(countMatch[1]) : 0,
        detail: rest,
        binary,
      });
    } else if (/\d+\s+files?\s+changed/i.test(line)) {
      summary = line;
    }
  }
  return { files, summary };
}

function unquoteGitPath(raw) {
  const s = raw.trim();
  if (s.startsWith('"') && s.endsWith('"')) {
    return s.slice(1, -1).replace(/\\(["\\])/g, '$1');
  }
  return s;
}

function parseDiffHeaderPath(line) {
  const body = line.slice('diff --git '.length);
  const quoted = /^"a\/((?:[^"\\]|\\.)+)"\s+"b\/((?:[^"\\]|\\.)+)"/.exec(body);
  if (quoted) {
    return { oldPath: unquoteGitPath(`"${quoted[1]}"`), newPath: unquoteGitPath(`"${quoted[2]}"`) };
  }
  const match = /^a\/(.+?)\s+b\/(.+)$/.exec(body);
  if (match) return { oldPath: match[1], newPath: match[2] };
  return { oldPath: body, newPath: body };
}

function parseUnifiedDiff(diffText) {
  if (typeof diffText !== 'string' || !diffText.trim()) return [];
  const rawLines = diffText.split(/\r?\n/);
  const files = [];
  let current = null;
  let oldLine = 0;
  let newLine = 0;
  let inHunk = false;

  const ensureFallbackFile = () => {
    if (!current) {
      current = {
        path: 'diff',
        oldPath: '',
        status: 'modified',
        added: 0,
        deleted: 0,
        binary: false,
        lines: [],
      };
      files.push(current);
    }
  };

  for (const line of rawLines) {
    if (line.startsWith('diff --git ')) {
      const { oldPath, newPath } = parseDiffHeaderPath(line);
      current = {
        path: newPath || oldPath,
        oldPath: oldPath !== newPath ? oldPath : '',
        status: 'modified',
        added: 0,
        deleted: 0,
        binary: false,
        lines: [],
      };
      files.push(current);
      inHunk = false;
      continue;
    }
    ensureFallbackFile();
    if (!inHunk) {
      if (line.startsWith('new file mode')) {
        current.status = 'added';
        continue;
      }
      if (line.startsWith('deleted file mode')) {
        current.status = 'deleted';
        continue;
      }
      if (line.startsWith('rename from ')) {
        current.oldPath = unquoteGitPath(line.slice('rename from '.length));
        current.status = 'renamed';
        continue;
      }
      if (line.startsWith('rename to ')) {
        current.path = unquoteGitPath(line.slice('rename to '.length));
        current.status = 'renamed';
        continue;
      }
      if (line.startsWith('Binary files ') || line.startsWith('GIT binary patch')) {
        current.binary = true;
        current.lines.push({ kind: 'meta', oldNum: '', newNum: '', sig: '', text: line });
        continue;
      }
      if (
        line.startsWith('index ') ||
        line.startsWith('old mode ') ||
        line.startsWith('new mode ') ||
        line.startsWith('similarity index ') ||
        line.startsWith('dissimilarity index ') ||
        line.startsWith('--- ') ||
        line.startsWith('+++ ')
      ) {
        if (line.startsWith('+++ b/')) {
          current.path = unquoteGitPath(line.slice('+++ b/'.length));
        }
        continue;
      }
    }

    if (line.startsWith('@@ ')) {
      inHunk = true;
      const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
      oldLine = m ? Number(m[1]) : 0;
      newLine = m ? Number(m[2]) : 0;
      current.lines.push({ kind: 'hunk', oldNum: '', newNum: '', sig: '', text: line });
      continue;
    }

    if (inHunk) {
      if (line.startsWith('+')) {
        current.added += 1;
        current.lines.push({ kind: 'add', oldNum: '', newNum: String(newLine++), sig: '+', text: line.slice(1) });
      } else if (line.startsWith('-')) {
        current.deleted += 1;
        current.lines.push({ kind: 'del', oldNum: String(oldLine++), newNum: '', sig: '−', text: line.slice(1) });
      } else if (line.startsWith('\\')) {
        current.lines.push({ kind: 'meta', oldNum: '', newNum: '', sig: '', text: line });
      } else {
        current.lines.push({
          kind: 'ctx',
          oldNum: String(oldLine++),
          newNum: String(newLine++),
          sig: ' ',
          text: line.startsWith(' ') ? line.slice(1) : line,
        });
      }
    } else if (line.length > 0) {
      current.lines.push({ kind: 'meta', oldNum: '', newNum: '', sig: '', text: line });
    }
  }
  return files;
}

function copyFor(english) {
  if (english) {
    return {
      reviewSidebar: 'Review sidebar',
      openSidebar: 'Open review sidebar',
      closeSidebar: 'Close sidebar',
      mainChat: 'Main Chat',
      agents: 'Agents',
      preview: 'Live Preview',
      pendingApprovals: 'Pending Approvals',
      reviewInChat: 'Open in Chat',
      currentReview: 'Current Review',
      changedFiles: 'Changed Files',
      allFiles: 'All files',
      stageProgress: 'Execution Progress',
      refresh: 'Refresh',
      noFeatureTitle: 'No changes ready for review',
      noFeatureBody: 'Start or track a task in Agents, or continue from Main Chat. Real candidate diffs and check results will appear here.',
      goAgents: 'Open Agents',
      goChat: 'Back to Chat',
      openPreview: 'Open Preview',
      updatePreview: 'Update in Preview',
      loadingTitle: 'Loading review state…',
      loadingDiff: 'Loading code diff…',
      retry: 'Retry',
      tabView: 'Visual',
      tabCode: 'Code',
      tabTests: 'Checks',
      slideCompare: 'Slide compare',
      sideBySide: 'Side by side',
      singleCompare: 'Single view',
      before: 'Before',
      after: 'After',
      dragSlider: 'Drag slider to compare',
      sliderAria: 'Before/after comparison split percentage',
      previewGroupAria: 'Preview version',
      refNotice: 'Manually captured local webpage screenshots for reference only (not an automatic render of the candidate commit).',
      notCapturedBefore: 'Before screenshot not captured',
      notCapturedAfter: 'After screenshot not captured',
      noShotTitle: 'No manual webpage comparison captured yet',
      noShotBodyCanPreview: 'Optional: open Live Preview to capture before/after screenshots of your local page for visual reference.',
      noShotBodyNoPreview: 'Visual before/after capture is available in desktop Live Preview. You can still inspect the real code diff and check results below.',
      summaryTitle: 'Requirements & Changed Files',
      noCodeYet: 'No code changes in the candidate yet.',
      viewCodeDiff: 'Inspect Code Diff',
      viewChecks: 'View checks',
      prevFile: 'Previous file',
      nextFile: 'Next file',
      fileStatus: { added: 'Added', deleted: 'Deleted', renamed: 'Renamed', modified: 'Modified' },
      binaryFile: 'Binary file changed',
      renamedNoDiff: 'Renamed without content changes.',
      emptyFileDiff: 'Empty file change.',
      showMoreLines: (n) => `Show remaining ${n} lines`,
      checksPanelTitle: 'Automated Check Command',
      checksPassed: 'Checks passed',
      checksFailed: 'Checks failed',
      checksRunning: 'Running automated checks…',
      checksPending: 'Waiting for implementation to finish before running checks.',
      checksUnknown: 'Check outcome is unknown or interrupted.',
      checksNoOutput: 'Check command exited with code 0 (no stdout/stderr).',
      checksNone: 'No check output recorded yet.',
      acceptanceTitle: 'Acceptance Criteria',
      acceptanceDefault: 'Workspace check command only (no custom criteria listed).',
      stagesTitle: 'Execution Stages',
      stageExplore: 'Explore',
      stageWork: 'Work',
      todoDone: 'Done',
      todoRunning: 'Running',
      todoWaiting: 'Pending',
      roundLabel: (n) => `Round ${n}`,
      unplannedTag: 'Queued',
      fileCount: (n) => `${n} ${n === 1 ? 'file' : 'files'}`,
      moreRequests: (n) => `+${n} more`,
      keepOriginalStop: 'Keep original & stop',
      requestChanges: 'Request changes',
      acceptChanges: 'Accept changes',
      cancel: 'Cancel',
      confirmStop: 'Confirm stop',
      sendFeedback: 'Send feedback',
      submitting: 'Working…',
      requestTitle: 'Request changes',
      requestNote: (card) => `Sends feedback to rework this candidate and invalidates approval card ${card}.`,
      requestPlaceholder: 'Describe what needs to be changed before accepting…',
      feedbackAria: 'Requested changes feedback',
      cancelTitle: 'Keep original & stop?',
      cancelNote: (id, branch) => `Stops task ${id}, discards unmerged candidate changes, and leaves branch "${branch}" unchanged.`,
      cardChangedNotice: 'Approval card changed. Review the updated candidate before acting.',
      checksRequiredNote: 'Automated checks must pass before these changes can be accepted.',
      mergedBanner: (branch, sha) => `Accepted and merged locally into ${branch} (${sha}).`,
      cancelledBanner: (branch) => `Stopped. Original branch ${branch} was kept without merging candidate changes.`,
      stuckTitle: 'Needs attention',
      stuckResumeHint: 'Recovery confirmation is available in Agents. You can inspect the diff here or stop and keep the original branch.',
      goRecover: 'Recover in Agents',
      inProgressNote: 'Review actions unlock once execution and checks complete.',
      cardLabel: (c) => `Card ${c}`,
      statusLabels: {
        planning: 'Planning',
        running: 'Running',
        verifying: 'Verifying',
        ready: 'Ready for review',
        landing: 'Merging',
        stuck: 'Needs attention',
        merged: 'Merged locally',
        cancelled: 'Stopped',
      },
      shortChecks: {
        passed: 'Checks passed',
        failed: 'Checks failed',
        verifying: 'Running checks',
        pending: 'Checks pending',
      },
    };
  }
  return {
    reviewSidebar: '审阅清单',
    openSidebar: '打开审阅清单',
    closeSidebar: '关闭清单',
    mainChat: 'IU 主会话',
    agents: 'Agent 编排',
    preview: '实时预览',
    pendingApprovals: '待授权工具',
    reviewInChat: '去聊天审批',
    currentReview: '待我审阅',
    changedFiles: '改动文件',
    allFiles: '全部文件',
    stageProgress: '执行进度',
    refresh: '刷新',
    noFeatureTitle: '当前没有待审阅的改动',
    noFeatureBody: '可在 Agent 编排中发起或跟进任务，或回到主会话继续对话。真实的候选代码差异与检查结果会在这里展示。',
    goAgents: '前往 Agent 编排',
    goChat: '回到主会话',
    openPreview: '打开实时预览',
    updatePreview: '去预览更新截图',
    loadingTitle: '正在加载审阅状态…',
    loadingDiff: '正在加载代码改动…',
    retry: '重试',
    tabView: '效果对比',
    tabCode: '代码改动',
    tabTests: '测试结果',
    slideCompare: '滑动对比',
    sideBySide: '并排对比',
    singleCompare: '单图对比',
    before: '修改前',
    after: '修改后',
    dragSlider: '拖动滑块对比',
    sliderAria: '修改前后的显示比例',
    previewGroupAria: '预览版本',
    refNotice: '以下为本机实时预览手动截取的网页参考图，仅作页面参考，不等于候选分支的自动渲染。',
    notCapturedBefore: '尚未截取修改前参考图',
    notCapturedAfter: '尚未截取修改后参考图',
    noShotTitle: '尚未截取网页效果参考图',
    noShotBodyCanPreview: '如需肉眼对比页面效果，可前往实时预览手动截取修改前/修改后截图作为参考。',
    noShotBodyNoPreview: '手动页面对比截图仅在桌面端实时预览中可用；你仍可直接审阅下方的真实代码改动与检查结果。',
    summaryTitle: '需求与改动摘要',
    noCodeYet: '候选分支暂时没有代码改动。',
    viewCodeDiff: '查看代码改动',
    viewChecks: '查看结果',
    prevFile: '上一个文件',
    nextFile: '下一个文件',
    fileStatus: { added: '新增', deleted: '删除', renamed: '重命名', modified: '修改' },
    binaryFile: '二进制文件已变更',
    renamedNoDiff: '仅重命名，无内容变更。',
    emptyFileDiff: '空文件变更。',
    showMoreLines: (n) => `展开剩余 ${n} 行`,
    checksPanelTitle: '自动检查命令',
    checksPassed: '检查通过',
    checksFailed: '检查失败',
    checksRunning: '正在运行自动检查…',
    checksPending: '等待执行阶段完成后运行检查。',
    checksUnknown: '检查中断或结果未知，请核对后再处理。',
    checksNoOutput: '检查命令已通过（退出码 0，无额外输出）。',
    checksNone: '暂无检查输出记录。',
    acceptanceTitle: '验收标准',
    acceptanceDefault: '使用工作区默认检查命令（未单独填写验收条目）。',
    stagesTitle: '执行阶段',
    stageExplore: '探索',
    stageWork: '实现',
    todoDone: '已完成',
    todoRunning: '执行中',
    todoWaiting: '待执行',
    roundLabel: (n) => `第 ${n} 轮`,
    unplannedTag: '待规划',
    fileCount: (n) => `${n} 个文件`,
    moreRequests: (n) => `另 ${n} 项追加`,
    keepOriginalStop: '保留原版并停止',
    requestChanges: '提出修改',
    acceptChanges: '接受改动',
    cancel: '取消',
    confirmStop: '确认停止',
    sendFeedback: '发送修改意见',
    submitting: '处理中…',
    requestTitle: '提出修改',
    requestNote: (card) => `发送后将按意见退回返工，当前审批卡 ${card} 将随之失效。`,
    requestPlaceholder: '写下需要修改的地方，例如具体细节或边界问题…',
    feedbackAria: '修改意见',
    cancelTitle: '保留原版并停止？',
    cancelNote: (id, branch) => `将停止任务 ${id}、放弃未合入的候选改动，原分支「${branch}」保持不变。`,
    cardChangedNotice: '审批卡已更新，表单已作废。请核对最新改动后再操作。',
    checksRequiredNote: '自动检查通过后才可接受这份改动。',
    mergedBanner: (branch, sha) => `已接受改动并合入本地分支 ${branch}（${sha}）。`,
    cancelledBanner: (branch) => `已停止任务并保留原版，未对分支 ${branch} 做任何合入。`,
    stuckTitle: '需要处理',
    stuckResumeHint: '如需恢复继续执行，请前往 Agent 编排确认；你也可以先在这里核对代码，或保留原版并停止。',
    goRecover: '去编排恢复',
    inProgressNote: '当前仍在推进中，待检查通过并生成审批卡后即可接受或提出修改。',
    cardLabel: (c) => `审批卡 ${c}`,
    statusLabels: {
      planning: '组长规划中',
      running: '执行中',
      verifying: '检查中',
      ready: '待我审阅',
      landing: '合入中',
      stuck: '需要处理',
      merged: '已合入本地',
      cancelled: '已保留原版',
    },
    shortChecks: {
      passed: '检查通过',
      failed: '检查失败',
      verifying: '检查中',
      pending: '等待检查',
    },
  };
}

function stageProgressInfo(feature) {
  const stages = Array.isArray(feature?.stages) ? feature.stages : [];
  let done = 0;
  let total = 0;
  for (const s of stages) {
    const todos = Array.isArray(s.todos) ? s.todos : [];
    const doneSet = new Set(Array.isArray(s.done) ? s.done : []);
    total += todos.length;
    done += todos.filter((t) => doneSet.has(t.key)).length;
  }
  const activeIdx =
    typeof feature?.activeStage === 'number' && stages[feature.activeStage]
      ? feature.activeStage
      : stages.findIndex((s) => (s.done?.length || 0) < (s.todos?.length || 0));
  const activeStage = activeIdx >= 0 ? stages[activeIdx] : stages[stages.length - 1] || null;
  return { done, total, activeIdx, activeStage };
}

function statusTone(status) {
  if (status === 'ready' || status === 'merged') return 'rv-good';
  if (status === 'stuck') return 'rv-danger';
  if (status === 'planning' || status === 'running' || status === 'verifying' || status === 'landing') return 'rv-blue';
  return '';
}

function checkSummaryInfo(feature, copy) {
  if (!feature) return { tone: 'rv-muted', iconName: 'clock', label: copy.shortChecks.pending, detail: '' };
  if (feature.checks) {
    const firstLine = (feature.checks.output || '')
      .split(/\r?\n/)
      .map((l) => l.trim())
      .find(Boolean) || '';
    return feature.checks.ok
      ? { tone: 'rv-good', iconName: 'pass', label: copy.shortChecks.passed, detail: firstLine }
      : { tone: 'rv-bad', iconName: 'warn', label: copy.shortChecks.failed, detail: firstLine };
  }
  if (feature.status === 'verifying') {
    return { tone: 'rv-blue', iconName: 'spin', label: copy.shortChecks.verifying, detail: '' };
  }
  if (feature.status === 'stuck') {
    return { tone: 'rv-danger', iconName: 'warn', label: copy.stuckTitle, detail: feature.error || '' };
  }
  return { tone: 'rv-muted', iconName: 'clock', label: copy.shortChecks.pending, detail: '' };
}

export function mountReview(root, api = {}) {
  const safeApi = {
    go: typeof api.go === 'function' ? api.go : () => {},
    run: typeof api.run === 'function' ? api.run : async () => false,
    diff: typeof api.diff === 'function' ? api.diff : async () => '',
    refresh: typeof api.refresh === 'function' ? api.refresh : () => {},
    canPreview: Boolean(api.canPreview),
  };

  let state = {
    feature: null,
    loading: false,
    error: '',
    busy: false,
    english: false,
    active: false,
    approvals: [],
    comparison: null,
  };

  const ui = {
    tab: 'view', // 'view' | 'code' | 'tests'
    slide: false,
    narrowSide: 'after', // 'before' | 'after'
    cut: 50,
    menuOpen: false,
    form: '', // '' | 'request' | 'cancel'
    formCard: '',
    cardInvalidated: false,
    draft: '',
    draftFeatureId: null,
    selectedFile: 'all', // 'all' | file path
    expandedFiles: new Set(),
    submitting: '', // '' | 'approve' | 'reject' | 'cancel'
  };

  const diffCache = {
    key: '',
    loading: false,
    error: '',
    raw: '',
    files: [],
    reqId: 0,
  };

  const narrowMQ = window.matchMedia('(max-width: 870px)');
  const singleMQ = window.matchMedia('(max-width: 720px)');

  // Build stable shell once so scrolling & input state survive state updates.
  root.innerHTML = `
    <div class="rv-desk">
      <aside class="rv-aside"></aside>
      <button type="button" class="rv-veil" data-rv-a="hide" tabindex="-1"></button>
      <div class="rv-main">
        <div class="rv-toolbar rv-between"></div>
        <div class="rv-scroll">
          <div class="rv-body">
            <div class="rv-banners"></div>
            <div class="rv-head-wrap"></div>
            <div class="rv-evidence"></div>
            <div class="rv-summary-wrap"></div>
          </div>
        </div>
        <div class="rv-actions-wrap"></div>
      </div>
    </div>
  `;

  const els = {
    desk: root.querySelector('.rv-desk'),
    aside: root.querySelector('.rv-aside'),
    veil: root.querySelector('.rv-veil'),
    main: root.querySelector('.rv-main'),
    toolbar: root.querySelector('.rv-toolbar'),
    scroll: root.querySelector('.rv-scroll'),
    banners: root.querySelector('.rv-banners'),
    headWrap: root.querySelector('.rv-head-wrap'),
    evidence: root.querySelector('.rv-evidence'),
    summaryWrap: root.querySelector('.rv-summary-wrap'),
    actionsWrap: root.querySelector('.rv-actions-wrap'),
  };

  const lastHtml = new WeakMap();

  function patchRegion(container, html) {
    if (lastHtml.get(container) === html) return false;
    const activeEl = document.activeElement;
    let focusKey = '';
    if (activeEl && container.contains(activeEl)) {
      focusKey = activeEl.getAttribute('data-rv-focus') || activeEl.id || '';
    }
    const scrollSnapshots = new Map();
    for (const sc of container.querySelectorAll('[data-rv-scroll]')) {
      scrollSnapshots.set(sc.getAttribute('data-rv-scroll'), {
        top: sc.scrollTop,
        left: sc.scrollLeft,
      });
    }
    const containerTop = container.scrollTop;
    const mainScrollTop = els.scroll.scrollTop;

    container.innerHTML = html;
    lastHtml.set(container, html);

    if (container === els.aside) container.scrollTop = containerTop;
    if (els.scroll.scrollTop !== mainScrollTop) els.scroll.scrollTop = mainScrollTop;
    for (const sc of container.querySelectorAll('[data-rv-scroll]')) {
      const saved = scrollSnapshots.get(sc.getAttribute('data-rv-scroll'));
      if (saved) {
        sc.scrollTop = saved.top;
        sc.scrollLeft = saved.left;
      }
    }
    if (focusKey) {
      const nextFocus =
        container.querySelector(`[data-rv-focus="${CSS.escape(focusKey)}"]`) ||
        (focusKey ? container.querySelector(`#${CSS.escape(focusKey)}`) : null);
      if (nextFocus && !nextFocus.disabled) {
        nextFocus.focus({ preventScroll: true });
      }
    }
    return true;
  }

  function isBusy() {
    return Boolean(state.busy || ui.submitting);
  }

  function featureDiffKey(feature) {
    if (!feature || !feature.id || !feature.head || feature.head === feature.base) return '';
    return `${feature.id}:${feature.base}:${feature.head}:${feature.card || ''}`;
  }

  function getFileList() {
    const f = state.feature;
    const key = featureDiffKey(f);
    if (key && diffCache.key === key && diffCache.files.length) {
      return diffCache.files.map((file) => ({
        path: file.path,
        added: file.added,
        deleted: file.deleted,
        binary: file.binary,
        status: file.status,
      }));
    }
    const parsedStat = parseStat(f?.stat);
    return parsedStat.files.map((item) => ({
      path: item.path,
      added: null,
      deleted: null,
      changes: item.changes,
      binary: item.binary,
      status: 'modified',
    }));
  }

  function validComparison() {
    const c = state.comparison;
    if (!c || typeof c !== 'object') return null;
    const before = isSafeImageSrc(c.before) ? c.before : '';
    const after = isSafeImageSrc(c.after) ? c.after : '';
    if (!before && !after) return null;
    return { before, after, url: typeof c.url === 'string' ? c.url : '' };
  }

  function ensureDiff(force = false) {
    const f = state.feature;
    const key = featureDiffKey(f);
    if (!key) {
      diffCache.key = '';
      diffCache.loading = false;
      diffCache.error = '';
      diffCache.raw = '';
      diffCache.files = [];
      return;
    }
    if (!force && diffCache.key === key && (diffCache.loading || (!diffCache.error && diffCache.raw !== ''))) {
      return;
    }
    const reqId = ++diffCache.reqId;
    diffCache.key = key;
    diffCache.loading = true;
    diffCache.error = '';
    render();
    Promise.resolve()
      .then(() => safeApi.diff(f))
      .then((text) => {
        if (diffCache.reqId !== reqId) return;
        if (featureDiffKey(state.feature) !== key) return;
        const raw = typeof text === 'string' ? text : '';
        diffCache.loading = false;
        diffCache.error = '';
        diffCache.raw = raw;
        diffCache.files = parseUnifiedDiff(raw);
        if (ui.selectedFile !== 'all' && !diffCache.files.some((file) => file.path === ui.selectedFile)) {
          ui.selectedFile = 'all';
        }
        render();
      })
      .catch((err) => {
        if (diffCache.reqId !== reqId) return;
        if (featureDiffKey(state.feature) !== key) return;
        diffCache.loading = false;
        diffCache.error = err instanceof Error ? err.message : String(err || 'Failed to load diff');
        diffCache.raw = '';
        diffCache.files = [];
        render();
      });
  }

  function buildAsideHtml(copy) {
    const f = state.feature;
    const approvals = Array.isArray(state.approvals) ? state.approvals : [];
    const files = getFileList();
    const prog = stageProgressInfo(f);
    const checkInfo = checkSummaryInfo(f, copy);
    const reviewCount = f && !['merged', 'cancelled'].includes(f.status) ? 1 : 0;

    const navBtn = (action, ic, label) =>
      `<button type="button" class="rv-side-nav" data-rv-a="${action}" data-rv-focus="nav-${action}">${icon(ic)}<span>${esc(label)}</span></button>`;

    const approvalsHtml = approvals.length
      ? `<div class="rv-section">${icon('shield')}<span>${esc(copy.pendingApprovals)}</span><span class="rv-count rv-bad">${approvals.length}</span></div>` +
        approvals
          .map(
            (a, idx) =>
              `<button type="button" class="rv-item" data-rv-a="approval:${idx}" data-rv-focus="approval-${idx}">
                <div class="rv-between"><span class="rv-flag rv-bad">${icon('warn')}<span>${esc(a.name || 'Tool')}</span></span><span class="rv-tiny rv-blue">${esc(copy.reviewInChat)}</span></div>
                ${a.reason ? `<span class="rv-item-meta">${esc(a.reason)}</span>` : ''}
              </button>`
          )
          .join('')
      : '';

    let currentCardHtml = `<p class="rv-aside-empty">${esc(copy.noFeatureTitle)}</p>`;
    if (f) {
      const goal = f.requests?.[0]?.goal || f.id;
      const statusLabel = copy.statusLabels[f.status] || f.status;
      currentCardHtml = `
        <button type="button" class="rv-item rv-sel" data-rv-a="focus-review" data-rv-focus="current-review">
          <div class="rv-between rv-item-meta">
            <span class="rv-tag ${statusTone(f.status)}">${esc(statusLabel)}</span>
            <span class="rv-mono">${esc(f.id)}</span>
          </div>
          <span class="rv-item-title">${esc(goal)}</span>
          <span class="rv-flag ${checkInfo.tone}">${icon(checkInfo.iconName, checkInfo.iconName === 'spin' ? 'rv-spin' : '')}<span>${esc(checkInfo.label)}</span></span>
        </button>`;
    }

    const filesHtml = files.length
      ? `<div class="rv-section">${icon('file')}<span>${esc(copy.changedFiles)}</span><span class="rv-count">${files.length}</span></div>` +
        `<button type="button" class="rv-file-item${ui.tab === 'code' && ui.selectedFile === 'all' ? ' rv-sel' : ''}" data-rv-a="file:all" data-rv-focus="file-all">
          ${icon('code')}<span class="rv-grow">${esc(copy.allFiles)}</span>
        </button>` +
        files
          .map((file, idx) => {
            const selected = ui.tab === 'code' && ui.selectedFile === file.path;
            const stats =
              file.added !== null
                ? `<span class="rv-good">+${file.added}</span><span class="rv-danger">−${file.deleted}</span>`
                : file.binary
                  ? `<span class="rv-muted">Bin</span>`
                  : `<span class="rv-muted">${file.changes}</span>`;
            return `<button type="button" class="rv-file-item${selected ? ' rv-sel' : ''}" data-rv-a="file:${idx}" data-rv-focus="file-${idx}" title="${esc(file.path)}">
              <span class="rv-file-name"><bdi>${esc(file.path)}</bdi></span>
              <span class="rv-file-stats">${stats}</span>
            </button>`;
          })
          .join('')
      : '';

    const progressHtml =
      f && prog.total > 0
        ? `<div class="rv-section">${esc(copy.stageProgress)}</div>
           <button type="button" class="rv-item${ui.tab === 'tests' ? ' rv-sel' : ''}" data-rv-a="tab:tests" data-rv-focus="aside-progress">
             <div class="rv-between rv-item-meta">
               <span>${esc(prog.activeStage?.name || copy.stagesTitle)}</span>
               <span>${prog.done} / ${prog.total}</span>
             </div>
             <div class="rv-bar"><i style="width:${Math.round((prog.done / prog.total) * 100)}%"></i></div>
           </button>`
        : '';

    const footMeta = f?.branch
      ? `<span class="rv-mono rv-tiny rv-foot-branch" title="${esc(f.branch)}">${esc(f.branch)}</span>`
      : '<span class="rv-foot-branch"></span>';

    return `
      <div class="rv-aside-head">
        <span>${esc(copy.reviewSidebar)}</span>
        <button type="button" class="rv-ic" data-rv-a="hide" data-rv-focus="hide-aside" aria-label="${esc(copy.closeSidebar)}">${icon('close')}</button>
      </div>
      ${navBtn('go:chat', 'chat', copy.mainChat)}
      ${navBtn('go:agents', 'agents', copy.agents)}
      ${safeApi.canPreview ? navBtn('go:preview', 'preview', copy.preview) : ''}
      ${approvalsHtml}
      <div class="rv-section rv-inbox">${icon('inbox')}<span>${esc(copy.currentReview)}</span><span class="rv-count">${reviewCount}</span></div>
      ${currentCardHtml}
      ${filesHtml}
      ${progressHtml}
      <div class="rv-foot">
        ${footMeta}
        <button type="button" data-rv-a="refresh" data-rv-focus="aside-refresh" ${state.loading ? 'disabled' : ''}>${icon('refresh', state.loading ? 'rv-spin' : '')}<span>${esc(copy.refresh)}</span></button>
      </div>
    `;
  }

  function buildToolbarHtml(copy) {
    const f = state.feature;
    const files = getFileList();
    const statusLabel = f ? copy.statusLabels[f.status] || f.status : copy.currentReview;
    const approvalsCount = Array.isArray(state.approvals) ? state.approvals.length : 0;

    let fileNav = '';
    if (f && ui.tab === 'code' && files.length > 1) {
      const idx = ui.selectedFile === 'all' ? -1 : files.findIndex((item) => item.path === ui.selectedFile);
      const posLabel = idx >= 0 ? `${idx + 1} / ${files.length}` : `${files.length}`;
      fileNav = `
        <div class="rv-row rv-arrows">
          <small>${esc(posLabel)}</small>
          <button type="button" class="rv-ic" data-rv-a="prev-file" data-rv-focus="prev-file" aria-label="${esc(copy.prevFile)}" ${idx === 0 ? 'disabled' : ''}>${icon('prev')}</button>
          <button type="button" class="rv-ic" data-rv-a="next-file" data-rv-focus="next-file" aria-label="${esc(copy.nextFile)}" ${idx === files.length - 1 ? 'disabled' : ''}>${icon('next')}</button>
        </div>
      `;
    }

    return `
      <div class="rv-row rv-trail">
        <button type="button" class="rv-ic rv-mobile" data-rv-a="menu" data-rv-focus="open-menu" aria-label="${esc(copy.openSidebar)}" aria-expanded="${ui.menuOpen}">
          ${icon('menu')}
          ${approvalsCount ? `<span class="rv-count rv-bad">${approvalsCount}</span>` : ''}
        </button>
        ${f?.branch ? `<span class="rv-row rv-muted rv-branch-label">${icon('branch')}<span>${esc(f.branch)}</span></span><span class="rv-muted rv-trail-sep">${icon('next')}</span>` : ''}
        <span>${esc(statusLabel)}</span>
        ${f?.id ? `<span class="rv-tag rv-mono">${esc(f.id)}</span>` : ''}
      </div>
      <div class="rv-row">
        ${fileNav}
        <button type="button" class="rv-ic" data-rv-a="refresh" data-rv-focus="toolbar-refresh" aria-label="${esc(copy.refresh)}" title="${esc(copy.refresh)}" ${state.loading ? 'disabled' : ''}>${icon('refresh', state.loading ? 'rv-spin' : '')}</button>
      </div>
    `;
  }

  function buildBannersHtml(copy) {
    const parts = [];
    if (state.error) {
      parts.push(`
        <div class="rv-notice rv-notice-error rv-between rv-wrap" role="alert">
          <div class="rv-row rv-grow">
            <span class="rv-danger">${icon('warn')}</span>
            <div class="rv-grow"><div class="rv-notice-title">${esc(state.error)}</div></div>
          </div>
          <button type="button" class="rv-btn-line rv-tiny" data-rv-a="refresh" data-rv-focus="err-refresh">${esc(copy.refresh)}</button>
        </div>
      `);
    }
    if (ui.cardInvalidated) {
      parts.push(`
        <div class="rv-notice rv-notice-warn rv-row" role="status">
          <span class="rv-bad">${icon('warn')}</span>
          <div class="rv-notice-title">${esc(copy.cardChangedNotice)}</div>
        </div>
      `);
    }
    const approvals = Array.isArray(state.approvals) ? state.approvals : [];
    if (approvals.length > 0) {
      for (let idx = 0; idx < approvals.length; idx += 1) {
        const a = approvals[idx];
        parts.push(`
          <div class="rv-notice rv-notice-warn rv-between rv-wrap" role="status">
            <div class="rv-row rv-grow">
              <span class="rv-bad">${icon('shield')}</span>
              <div class="rv-grow">
                <div class="rv-notice-title">${esc(copy.pendingApprovals)} · ${esc(a.name || 'Tool')}</div>
                ${a.reason ? `<div class="rv-notice-sub">${esc(a.reason)}</div>` : ''}
              </div>
            </div>
            <button type="button" class="rv-btn-line rv-tiny" data-rv-a="approval:${idx}" data-rv-focus="banner-approval-${idx}">${esc(copy.reviewInChat)}</button>
          </div>
        `);
      }
    }
    const f = state.feature;
    if (f?.status === 'merged') {
      parts.push(`
        <div class="rv-notice rv-notice-good rv-row" role="status">
          <span class="rv-good">${icon('pass')}</span>
          <div class="rv-notice-title">${esc(copy.mergedBanner(f.branch || '', (f.head || '').slice(0, 12)))}</div>
        </div>
      `);
    } else if (f?.status === 'cancelled') {
      parts.push(`
        <div class="rv-notice rv-row" role="status">
          <span class="rv-muted">${icon('back')}</span>
          <div class="rv-notice-title">${esc(copy.cancelledBanner(f.branch || ''))}</div>
        </div>
      `);
    } else if (f?.status === 'stuck') {
      parts.push(`
        <div class="rv-notice rv-notice-error rv-between rv-wrap" role="alert">
          <div class="rv-row rv-grow">
            <span class="rv-danger">${icon('warn')}</span>
            <div class="rv-grow">
              <div class="rv-notice-title">${esc(copy.stuckTitle)}</div>
              ${f.error ? `<div class="rv-notice-sub">${esc(f.error)}</div>` : ''}
              ${f.confirmation ? `<div class="rv-notice-sub">${esc(copy.stuckResumeHint)}</div>` : ''}
            </div>
          </div>
          ${f.confirmation ? `<button type="button" class="rv-btn-line rv-tiny" data-rv-a="go:agents" data-rv-focus="stuck-agents">${esc(copy.goRecover)}</button>` : ''}
        </div>
      `);
    }
    return parts.join('');
  }

  function buildHeadAndTabsHtml(copy) {
    const f = state.feature;
    if (!f) return '';
    const mainGoal = f.requests?.[0]?.goal || f.id;
    const extraReqCount = Math.max(0, (f.requests?.length || 0) - 1);
    const statusLabel = copy.statusLabels[f.status] || f.status;
    const files = getFileList();
    const cmp = validComparison();
    const canSlide = ui.tab === 'view' && Boolean(cmp && cmp.before && cmp.after);
    const checkDot = f.checks ? (f.checks.ok ? 'rv-good' : 'rv-bad') : '';

    const subItems = [
      f.card ? `<span class="rv-tag rv-mono">${esc(copy.cardLabel(f.card))}</span>` : `<span class="rv-tag ${statusTone(f.status)}">${esc(statusLabel)}</span>`,
      f.rounds ? `<span>${esc(copy.roundLabel(f.rounds))}</span>` : '',
      files.length ? `<span>${esc(copy.fileCount(files.length))}</span>` : '',
      f.head && f.base && f.head !== f.base
        ? `<span class="rv-mono rv-hide-s">${esc(f.base.slice(0, 7))}..${esc(f.head.slice(0, 7))}</span>`
        : '',
      extraReqCount > 0 ? `<span class="rv-tag">${esc(copy.moreRequests(extraReqCount))}</span>` : '',
    ].filter(Boolean);

    const tabs = [
      ['view', 'compare', copy.tabView, ''],
      ['code', 'code', copy.tabCode, files.length ? `<span class="rv-tab-badge">${files.length}</span>` : ''],
      ['tests', 'test', copy.tabTests, checkDot ? `<span class="rv-tab-dot ${checkDot}"></span>` : ''],
    ];

    const modeBtn = canSlide
      ? `<button type="button" class="rv-mode" data-rv-a="toggle-slide" data-rv-focus="toggle-slide">
           ${icon(ui.slide ? 'compare' : 'slide')}
           <span>${esc(ui.slide ? (singleMQ.matches ? copy.singleCompare : copy.sideBySide) : copy.slideCompare)}</span>
         </button>`
      : ui.tab === 'code' && featureDiffKey(f)
        ? `<button type="button" class="rv-mode" data-rv-a="reload-diff" data-rv-focus="reload-diff" ${diffCache.loading ? 'disabled' : ''}>
             ${icon('refresh', diffCache.loading ? 'rv-spin' : '')}
             <span>${esc(copy.refresh)}</span>
           </button>`
        : '';

    return `
      <div class="rv-head">
        <h1>${esc(mainGoal)}</h1>
        <div class="rv-row rv-sub">
          ${subItems.join('<i class="rv-dot rv-hide-s"></i>')}
        </div>
      </div>
      <div class="rv-tabs rv-row" role="tablist">
        ${tabs
          .map(
            ([key, ic, label, badge]) =>
              `<button type="button" role="tab" aria-selected="${ui.tab === key}" class="${ui.tab === key ? 'rv-on' : ''}" data-rv-a="tab:${key}" data-rv-focus="tab-${key}">
                ${icon(ic)}<span>${esc(label)}</span>${badge}
              </button>`
          )
          .join('')}
        ${modeBtn}
      </div>
    `;
  }

  function buildOverviewSummaryHtml(copy) {
    const f = state.feature;
    const files = getFileList();
    const requests = Array.isArray(f?.requests) ? f.requests : [];
    const reqRows = requests
      .map((req, idx) => {
        const unplanned = typeof f.planned === 'number' && idx >= f.planned;
        const acc = Array.isArray(req.acceptance) && req.acceptance.length
          ? `<p class="rv-note">${req.acceptance.map((item, j) => `A${j + 1} · ${esc(item)}`).join('<br>')}</p>`
          : '';
        if (idx === 0 && !acc && !unplanned) return '';
        return `
          <div class="rv-panel-row">
            ${
              idx > 0 || unplanned
                ? `<div class="rv-between rv-wrap"><b>${idx > 0 ? '+ ' : ''}${esc(req.goal)}</b>${unplanned ? `<span class="rv-tag rv-blue">${esc(copy.unplannedTag)}</span>` : ''}</div>`
                : ''
            }
            ${acc}
          </div>
        `;
      })
      .filter(Boolean)
      .join('');

    const fileRows = files.length
      ? files
          .slice(0, 8)
          .map((file, idx) => {
            const stats =
              file.added !== null
                ? `<span class="rv-good">+${file.added}</span><span class="rv-danger">−${file.deleted}</span>`
                : file.binary
                  ? `<span class="rv-muted">Bin</span>`
                  : `<span class="rv-muted">${file.changes}</span>`;
            return `
              <button type="button" class="rv-file-btn rv-between" data-rv-a="file:${idx}" data-rv-focus="sum-file-${idx}">
                <span class="rv-row rv-grow">${icon('file')}<span class="rv-mono rv-tiny rv-path-text">${esc(file.path)}</span></span>
                <span class="rv-file-stats">${stats}</span>
              </button>
            `;
          })
          .join('')
      : `<div class="rv-panel-row rv-note">${esc(copy.noCodeYet)}</div>`;

    return `
      <div class="rv-panel">
        <div class="rv-panel-head rv-between rv-wrap">
          <span>${esc(copy.summaryTitle)}</span>
          ${files.length ? `<button type="button" class="rv-blue rv-tiny" data-rv-a="tab:code" data-rv-focus="sum-open-code">${esc(copy.viewCodeDiff)}${icon('next')}</button>` : ''}
        </div>
        ${reqRows}
        ${fileRows}
      </div>
    `;
  }

  function buildVisualTabHtml(copy) {
    const cmp = validComparison();
    if (!cmp) {
      return `
        <div class="rv-stack">
          <div class="rv-panel">
            <div class="rv-overview-empty">
              <div class="rv-overview-copy">
                <b>${esc(copy.noShotTitle)}</b>
                <p class="rv-note">${esc(safeApi.canPreview ? copy.noShotBodyCanPreview : copy.noShotBodyNoPreview)}</p>
              </div>
              ${safeApi.canPreview ? `<button type="button" class="rv-btn-line rv-tiny" data-rv-a="go:preview" data-rv-focus="empty-open-preview">${icon('preview')}<span>${esc(copy.openPreview)}</span></button>` : ''}
            </div>
          </div>
          ${state.feature ? buildOverviewSummaryHtml(copy) : ''}
        </div>
      `;
    }

    const refBar = `
      <div class="rv-ref-note">
        <div class="rv-grow">
          <div>${esc(copy.refNotice)}</div>
          ${cmp.url ? `<div class="rv-ref-url" title="${esc(cmp.url)}">${esc(cmp.url)}</div>` : ''}
        </div>
        ${safeApi.canPreview ? `<button type="button" class="rv-btn-line rv-tiny" data-rv-a="go:preview" data-rv-focus="ref-open-preview">${icon('preview')}<span>${esc(copy.updatePreview)}</span></button>` : ''}
      </div>
    `;

    let stageHtml = '';
    if (ui.slide && cmp.before && cmp.after) {
      stageHtml = `
        <div class="rv-stage rv-full">
          <div class="rv-col">
            <div class="rv-caption rv-between">
              <b>${esc(copy.before)}</b>
              <span class="rv-tiny rv-muted">${esc(copy.dragSlider)}</span>
              <b>${esc(copy.after)}</b>
            </div>
            <div class="rv-sliding" style="--rv-cut:${ui.cut}%">
              <img src="${esc(cmp.before)}" alt="${esc(copy.before)}" draggable="false" />
              <div class="rv-second"><img src="${esc(cmp.after)}" alt="${esc(copy.after)}" draggable="false" /></div>
              <div class="rv-grip"><span>${icon('slide')}</span></div>
              <input class="rv-slider" type="range" min="0" max="100" value="${ui.cut}" aria-label="${esc(copy.sliderAria)}" data-rv-focus="cmp-slider" />
            </div>
          </div>
        </div>
      `;
    } else if (singleMQ.matches && cmp.before && cmp.after) {
      const showingBefore = ui.narrowSide === 'before';
      stageHtml = `
        <div class="rv-stage rv-single">
          <div class="rv-version rv-between rv-wrap">
            <div class="rv-switch" role="group" aria-label="${esc(copy.previewGroupAria)}">
              <button type="button" data-rv-a="side:before" data-rv-focus="side-before" aria-pressed="${showingBefore}">${esc(copy.before)}</button>
              <button type="button" data-rv-a="side:after" data-rv-focus="side-after" aria-pressed="${!showingBefore}">${esc(copy.after)}</button>
            </div>
          </div>
          <div class="rv-shot-frame">
            <img src="${esc(showingBefore ? cmp.before : cmp.after)}" alt="${esc(showingBefore ? copy.before : copy.after)}" />
          </div>
        </div>
      `;
    } else {
      const renderSide = (label, src, missingText) => `
        <div class="rv-col">
          <div class="rv-caption rv-between"><b>${esc(label)}</b></div>
          <div class="rv-shot-frame">
            ${src ? `<img src="${esc(src)}" alt="${esc(label)}" />` : `<div class="rv-shot-missing">${esc(missingText)}</div>`}
          </div>
        </div>
      `;
      stageHtml = `
        <div class="rv-stage">
          ${renderSide(copy.before, cmp.before, copy.notCapturedBefore)}
          ${renderSide(copy.after, cmp.after, copy.notCapturedAfter)}
          <span class="rv-arrow" aria-hidden="true">${icon('right')}</span>
        </div>
      `;
    }

    return `<div class="rv-stack">${refBar}${stageHtml}${state.feature ? buildOverviewSummaryHtml(copy) : ''}</div>`;
  }

  function buildCodeTabHtml(copy) {
    const f = state.feature;
    if (!f) return '';
    const key = featureDiffKey(f);
    if (!key) {
      return `
        <div class="rv-panel">
          <div class="rv-panel-row rv-note">${esc(copy.noCodeYet)}</div>
        </div>
      `;
    }
    if (diffCache.loading && diffCache.key === key) {
      return `
        <div class="rv-panel">
          <div class="rv-panel-row rv-row rv-muted">${icon('spin', 'rv-spin')}<span>${esc(copy.loadingDiff)}</span></div>
        </div>
      `;
    }
    if (diffCache.error && diffCache.key === key) {
      return `
        <div class="rv-panel">
          <div class="rv-panel-row rv-between rv-wrap">
            <div class="rv-row rv-grow"><span class="rv-danger">${icon('warn')}</span><span>${esc(diffCache.error)}</span></div>
            <button type="button" class="rv-btn-line rv-tiny" data-rv-a="reload-diff" data-rv-focus="retry-diff">${esc(copy.retry)}</button>
          </div>
        </div>
      `;
    }
    if (!diffCache.files.length) {
      return `
        <div class="rv-panel">
          <div class="rv-panel-row rv-note">${esc(copy.noCodeYet)}</div>
        </div>
      `;
    }

    const chips =
      diffCache.files.length > 1
        ? `<div class="rv-file-chips">
             <button type="button" class="rv-chip${ui.selectedFile === 'all' ? ' rv-on' : ''}" data-rv-a="file:all" data-rv-focus="chip-all">${esc(copy.allFiles)} (${diffCache.files.length})</button>
             ${diffCache.files
               .map((file, idx) => {
                 const shortName = file.path.split('/').pop() || file.path;
                 const active = ui.selectedFile === file.path;
                 return `<button type="button" class="rv-chip${active ? ' rv-on' : ''}" data-rv-a="file:${idx}" data-rv-focus="chip-${idx}" title="${esc(file.path)}">
                   <span class="rv-chip-name">${esc(shortName)}</span>
                   <span class="rv-file-stats"><span class="rv-good">+${file.added}</span><span class="rv-danger">−${file.deleted}</span></span>
                 </button>`;
               })
               .join('')}
           </div>`
        : '';

    const visibleFiles =
      ui.selectedFile === 'all'
        ? diffCache.files
        : diffCache.files.filter((file) => file.path === ui.selectedFile);

    const panels = visibleFiles
      .map((file) => {
        const expanded = ui.expandedFiles.has(file.path);
        const lines = expanded ? file.lines : file.lines.slice(0, MAX_INLINE_DIFF_LINES);
        const remaining = file.lines.length - lines.length;
        const statusLabel = copy.fileStatus[file.status] || '';
        const titleText = file.oldPath ? `${file.oldPath} → ${file.path}` : file.path;
        const bodyHtml = file.binary && !lines.length
          ? `<div class="rv-panel-row rv-note">${esc(copy.binaryFile)}</div>`
          : !lines.length
            ? `<div class="rv-panel-row rv-note">${esc(file.status === 'renamed' ? copy.renamedNoDiff : copy.emptyFileDiff)}</div>`
            : `<div class="rv-code" data-rv-scroll="code:${esc(file.path)}">${lines
                .map(
                  (ln) =>
                    `<div class="rv-diff-line rv-${ln.kind}"><span class="rv-ln">${esc(ln.oldNum)}</span><span class="rv-ln">${esc(ln.newNum)}</span><span class="rv-sig">${esc(ln.sig)}</span><span class="rv-txt">${esc(ln.text)}</span></div>`
                )
                .join('')}</div>`;
        const moreBtn =
          remaining > 0
            ? `<div class="rv-diff-more"><button type="button" class="rv-btn-line rv-tiny" data-rv-a="expand:${esc(file.path)}" data-rv-focus="expand-${esc(file.path)}">${esc(copy.showMoreLines(remaining))}</button></div>`
            : '';

        return `
          <div class="rv-panel">
            <div class="rv-panel-head rv-between rv-wrap">
              <span class="rv-row rv-grow">${icon('file')}<span class="rv-mono rv-path-text">${esc(titleText)}</span>${statusLabel && file.status !== 'modified' ? `<span class="rv-tag">${esc(statusLabel)}</span>` : ''}</span>
              <span class="rv-file-stats"><span class="rv-good">+${file.added}</span><span class="rv-danger">−${file.deleted}</span></span>
            </div>
            ${bodyHtml}
            ${moreBtn}
          </div>
        `;
      })
      .join('');

    return `${chips}<div class="rv-stack">${panels}</div>`;
  }

  function buildTestsTabHtml(copy) {
    const f = state.feature;
    if (!f) return '';
    const checkInfo = checkSummaryInfo(f, copy);
    let checkBody = '';
    if (f.checks) {
      const output = (f.checks.output || '').trim();
      checkBody = output
        ? `<pre class="rv-log" data-rv-scroll="check-log">${esc(output)}</pre>`
        : `<div class="rv-panel-row rv-note">${esc(f.checks.ok ? copy.checksNoOutput : copy.checksFailed)}</div>`;
    } else if (f.status === 'verifying') {
      checkBody = `<div class="rv-panel-row rv-row rv-blue">${icon('spin', 'rv-spin')}<span>${esc(copy.checksRunning)}</span></div>`;
    } else if (f.status === 'stuck') {
      checkBody = `<div class="rv-panel-row rv-note">${esc(f.error || copy.checksUnknown)}</div>`;
    } else {
      checkBody = `<div class="rv-panel-row rv-note">${esc(copy.checksPending)}</div>`;
    }

    const checksCard = `
      <div class="rv-panel">
        <div class="rv-panel-head rv-between rv-wrap">
          <span class="rv-row">${icon('test')}<span>${esc(copy.checksPanelTitle)}</span></span>
          <span class="rv-flag ${checkInfo.tone}">${icon(checkInfo.iconName, checkInfo.iconName === 'spin' ? 'rv-spin' : '')}<span>${esc(checkInfo.label)}</span></span>
        </div>
        ${checkBody}
      </div>
    `;

    const criteria = (f.requests || []).flatMap((r) => (Array.isArray(r.acceptance) ? r.acceptance : []));
    const acceptanceCard = `
      <div class="rv-panel">
        <div class="rv-panel-head rv-between">
          <span>${esc(copy.acceptanceTitle)}</span>
          <span class="rv-tiny rv-muted">${criteria.length}</span>
        </div>
        ${
          criteria.length
            ? criteria
                .map(
                  (item, i) => `
                <div class="rv-check-row">
                  <span class="rv-tag rv-mono">A${i + 1}</span>
                  <div class="rv-grow"><b>${esc(item)}</b></div>
                </div>
              `
                )
                .join('')
            : `<div class="rv-panel-row rv-note">${esc(copy.acceptanceDefault)}</div>`
        }
      </div>
    `;

    const stages = Array.isArray(f.stages) ? f.stages : [];
    const prog = stageProgressInfo(f);
    const runningSet = new Set(Array.isArray(f.runningKeys) ? f.runningKeys : []);
    const stagesCard = stages.length
      ? `
        <div class="rv-panel">
          <div class="rv-panel-head rv-between rv-wrap">
            <span>${esc(copy.stagesTitle)}${f.rounds ? ` · ${esc(copy.roundLabel(f.rounds))}` : ''}</span>
            <span class="rv-tiny rv-muted">${prog.done} / ${prog.total}</span>
          </div>
          ${stages
            .map((stage, sIdx) => {
              const doneSet = new Set(Array.isArray(stage.done) ? stage.done : []);
              const todos = Array.isArray(stage.todos) ? stage.todos : [];
              const kindLabel = stage.kind === 'explore' ? copy.stageExplore : copy.stageWork;
              const todoRows = todos
                .map((todo) => {
                  const isDone = doneSet.has(todo.key);
                  const isRunning = !isDone && sIdx === f.activeStage && runningSet.has(todo.key);
                  const tone = isDone ? 'rv-good' : isRunning ? 'rv-blue' : 'rv-muted';
                  const ic = isDone ? 'pass' : isRunning ? 'spin' : 'clock';
                  const stLabel = isDone ? copy.todoDone : isRunning ? copy.todoRunning : copy.todoWaiting;
                  return `
                    <div class="rv-check-row">
                      <span class="${tone}">${icon(ic, isRunning ? 'rv-spin' : '')}</span>
                      <div class="rv-grow">
                        <b>${esc(todo.key)}</b>
                        <p>${esc(todo.goal)}</p>
                      </div>
                      <span class="rv-tiny ${tone}">${esc(stLabel)}</span>
                    </div>
                  `;
                })
                .join('');
              const findingsHtml =
                Array.isArray(stage.findings) && stage.findings.length
                  ? `<div class="rv-panel-row">${stage.findings.map((fd) => `<div class="rv-finding">${esc(fd)}</div>`).join('')}</div>`
                  : '';
              return `
                <div class="rv-panel-row rv-between rv-stage-banner">
                  <span class="rv-row"><b>${esc(stage.name)}</b><span class="rv-tag">${esc(kindLabel)}</span></span>
                  <span class="rv-tiny rv-muted">${doneSet.size} / ${todos.length}</span>
                </div>
                ${todoRows}
                ${findingsHtml}
              `;
            })
            .join('')}
        </div>
      `
      : '';

    return `<div class="rv-stack">${checksCard}${acceptanceCard}${stagesCard}</div>`;
  }

  function buildEvidenceHtml(copy) {
    if (state.loading && !state.feature) {
      return `
        <div class="rv-empty">
          ${icon('spin', 'rv-spin')}
          <h2>${esc(copy.loadingTitle)}</h2>
        </div>
      `;
    }
    if (!state.feature) {
      const cmp = validComparison();
      return `
        <div class="rv-stack" style="flex:1;padding-top:16px;">
          ${cmp ? buildVisualTabHtml(copy) : ''}
          <div class="rv-empty">
            ${icon('inbox')}
            <h2>${esc(copy.noFeatureTitle)}</h2>
            <p class="rv-note">${esc(copy.noFeatureBody)}</p>
            <div class="rv-row rv-wrap" style="justify-content:center;margin-top:6px;">
              <button type="button" class="rv-btn-primary rv-act" data-rv-a="go:agents" data-rv-focus="empty-agents">${icon('agents')}<span>${esc(copy.goAgents)}</span></button>
              <button type="button" class="rv-btn-line rv-act" data-rv-a="go:chat" data-rv-focus="empty-chat">${icon('chat')}<span>${esc(copy.goChat)}</span></button>
              ${safeApi.canPreview ? `<button type="button" class="rv-btn-line rv-act" data-rv-a="go:preview" data-rv-focus="empty-preview">${icon('preview')}<span>${esc(copy.openPreview)}</span></button>` : ''}
            </div>
          </div>
        </div>
      `;
    }
    if (ui.tab === 'code') return buildCodeTabHtml(copy);
    if (ui.tab === 'tests') return buildTestsTabHtml(copy);
    return buildVisualTabHtml(copy);
  }

  function buildSummaryHtml(copy) {
    const f = state.feature;
    if (!f || ui.tab === 'tests') return '';
    const info = checkSummaryInfo(f, copy);
    const prog = stageProgressInfo(f);
    const fallbackDetail = prog.total ? `${prog.done} / ${prog.total}` : '';
    const detail = info.detail || fallbackDetail;
    return `
      <div class="rv-summary rv-row">
        <span class="rv-flag ${info.tone}">${icon(info.iconName, info.iconName === 'spin' ? 'rv-spin' : '')}<span>${esc(info.label)}</span></span>
        ${detail ? `<span class="rv-detail">${esc(detail)}</span>` : ''}
        <button type="button" class="rv-push" data-rv-a="tab:tests" data-rv-focus="summary-checks">
          <span>${esc(copy.viewChecks)}</span>${icon('next')}
        </button>
      </div>
    `;
  }

  function renderActions(copy) {
    const f = state.feature;
    if (!f) {
      patchRegion(els.actionsWrap, '');
      return;
    }

    const busy = isBusy();
    const canReject = f.status === 'ready' && Boolean(f.card);
    const canApprove = canReject && f.checks?.ok === true;
    const canCancel = !['merged', 'cancelled'].includes(f.status);

    // Keep textarea untouched while the same card's request form stays open.
    if (ui.form === 'request' && canReject && ui.formCard === f.card) {
      const existingTextarea = els.actionsWrap.querySelector('#rv-feedback');
      if (existingTextarea) {
        const titleEl = els.actionsWrap.querySelector('[data-rv-slot="req-title"]');
        const cardEl = els.actionsWrap.querySelector('[data-rv-slot="req-card"]');
        const noteEl = els.actionsWrap.querySelector('[data-rv-slot="req-note"]');
        const cancelBtn = els.actionsWrap.querySelector('[data-rv-a="form-cancel"]');
        const submitBtn = els.actionsWrap.querySelector('[data-rv-a="submit-reject"]');
        if (titleEl) titleEl.textContent = copy.requestTitle;
        if (cardEl) cardEl.textContent = copy.cardLabel(ui.formCard);
        if (noteEl) noteEl.textContent = copy.requestNote(ui.formCard);
        existingTextarea.placeholder = copy.requestPlaceholder;
        existingTextarea.setAttribute('aria-label', copy.feedbackAria);
        existingTextarea.disabled = busy;
        if (cancelBtn) {
          cancelBtn.textContent = copy.cancel;
          cancelBtn.disabled = busy;
        }
        if (submitBtn) {
          submitBtn.dataset.rvCard = ui.formCard;
          submitBtn.disabled = busy || !ui.draft.trim();
          submitBtn.innerHTML =
            ui.submitting === 'reject'
              ? `${icon('spin', 'rv-spin')}<span>${esc(copy.submitting)}</span>`
              : `<span>${esc(copy.sendFeedback)}</span>${icon('send')}`;
        }
        return;
      }

      const html = `
        <div class="rv-actions-inner">
          <div class="rv-formbox">
            <div class="rv-between rv-wrap">
              <h2 data-rv-slot="req-title">${esc(copy.requestTitle)}</h2>
              <span class="rv-tag rv-mono" data-rv-slot="req-card">${esc(copy.cardLabel(ui.formCard))}</span>
            </div>
            <p class="rv-note" data-rv-slot="req-note">${esc(copy.requestNote(ui.formCard))}</p>
            <textarea id="rv-feedback" data-rv-focus="rv-feedback" maxlength="4000" aria-label="${esc(copy.feedbackAria)}" placeholder="${esc(copy.requestPlaceholder)}" ${busy ? 'disabled' : ''}>${esc(ui.draft)}</textarea>
            <div class="rv-form-btns">
              <button type="button" class="rv-act rv-btn-line" data-rv-a="form-cancel" data-rv-focus="form-cancel" ${busy ? 'disabled' : ''}>${esc(copy.cancel)}</button>
              <button type="button" class="rv-act rv-btn-primary rv-form-submit" data-rv-a="submit-reject" data-rv-card="${esc(ui.formCard)}" data-rv-focus="submit-reject" ${busy || !ui.draft.trim() ? 'disabled' : ''}>
                ${ui.submitting === 'reject' ? `${icon('spin', 'rv-spin')}<span>${esc(copy.submitting)}</span>` : `<span>${esc(copy.sendFeedback)}</span>${icon('send')}`}
              </button>
            </div>
          </div>
        </div>
      `;
      patchRegion(els.actionsWrap, html);
      return;
    }

    if (ui.form === 'cancel' && canCancel) {
      const html = `
        <div class="rv-actions-inner">
          <div class="rv-formbox">
            <h2>${esc(copy.cancelTitle)}</h2>
            <p class="rv-note">${esc(copy.cancelNote(f.id, f.branch || ''))}</p>
            <div class="rv-form-btns">
              <button type="button" class="rv-act rv-btn-line" data-rv-a="form-cancel" data-rv-focus="form-cancel" ${busy ? 'disabled' : ''}>${esc(copy.cancel)}</button>
              <button type="button" class="rv-act rv-btn-danger rv-form-submit" data-rv-a="confirm-cancel" data-rv-focus="confirm-cancel" ${busy ? 'disabled' : ''}>
                ${ui.submitting === 'cancel' ? `${icon('spin', 'rv-spin')}<span>${esc(copy.submitting)}</span>` : `${icon('back')}<span>${esc(copy.confirmStop)}</span>`}
              </button>
            </div>
          </div>
        </div>
      `;
      patchRegion(els.actionsWrap, html);
      return;
    }

    if (canReject) {
      const editClass = canApprove ? 'rv-btn-line' : 'rv-btn-primary';
      const approveBtn = canApprove
        ? `<button type="button" class="rv-act rv-btn-primary" data-rv-a="approve-now" data-rv-card="${esc(f.card)}" data-rv-focus="accept-changes" ${busy ? 'disabled' : ''}>
             ${ui.submitting === 'approve' ? `${icon('spin', 'rv-spin')}<span>${esc(copy.submitting)}</span>` : `${icon('check')}<span>${esc(copy.acceptChanges)}</span>`}
           </button>`
        : `<span class="rv-note">${esc(copy.checksRequiredNote)}</span>`;
      const html = `
        <div class="rv-actions-inner">
          <div class="rv-actions rv-between">
            <button type="button" class="rv-act rv-plain-act" data-rv-a="open-cancel" data-rv-focus="open-cancel" ${busy ? 'disabled' : ''}>
              ${icon('back')}<span>${esc(copy.keepOriginalStop)}</span>
            </button>
            <div class="rv-actions-group">
              ${!canApprove ? approveBtn : ''}
              <button type="button" class="rv-act ${editClass}" data-rv-a="open-request" data-rv-card="${esc(f.card)}" data-rv-focus="open-request" ${busy ? 'disabled' : ''}>
                ${icon('edit')}<span>${esc(copy.requestChanges)}</span>
              </button>
              ${canApprove ? approveBtn : ''}
            </div>
          </div>
        </div>
      `;
      patchRegion(els.actionsWrap, html);
      return;
    }

    if (canCancel) {
      const html = `
        <div class="rv-actions-inner">
          <div class="rv-actions rv-between">
            <button type="button" class="rv-act rv-plain-act" data-rv-a="open-cancel" data-rv-focus="open-cancel" ${busy ? 'disabled' : ''}>
              ${icon('back')}<span>${esc(copy.keepOriginalStop)}</span>
            </button>
            <div class="rv-actions-group">
              <span class="rv-note">${esc(f.status === 'stuck' ? copy.stuckResumeHint : copy.inProgressNote)}</span>
              <button type="button" class="rv-act rv-btn-line" data-rv-a="go:agents" data-rv-focus="act-agents">
                ${icon('agents')}<span>${esc(f.status === 'stuck' && f.confirmation ? copy.goRecover : copy.goAgents)}</span>
              </button>
            </div>
          </div>
        </div>
      `;
      patchRegion(els.actionsWrap, html);
      return;
    }

    // Closed feature (merged / cancelled)
    const html = `
      <div class="rv-actions-inner">
        <div class="rv-actions rv-between">
          <button type="button" class="rv-act rv-btn-line" data-rv-a="go:chat" data-rv-focus="closed-chat">
            ${icon('chat')}<span>${esc(copy.goChat)}</span>
          </button>
          <button type="button" class="rv-act rv-btn-primary" data-rv-a="go:agents" data-rv-focus="closed-agents">
            ${icon('agents')}<span>${esc(copy.goAgents)}</span>
          </button>
        </div>
      </div>
    `;
    patchRegion(els.actionsWrap, html);
  }

  function render() {
    const copy = copyFor(Boolean(state.english));
    const cmp = validComparison();
    if (!cmp || !cmp.before || !cmp.after) {
      ui.slide = false;
    }

    els.desk.classList.toggle('rv-open', ui.menuOpen);
    els.aside.setAttribute('aria-label', copy.reviewSidebar);
    els.veil.setAttribute('aria-label', copy.closeSidebar);
    if (narrowMQ.matches && ui.menuOpen) {
      els.main.setAttribute('inert', '');
    } else {
      els.main.removeAttribute('inert');
    }

    patchRegion(els.aside, buildAsideHtml(copy));
    patchRegion(els.toolbar, buildToolbarHtml(copy));
    patchRegion(els.banners, buildBannersHtml(copy));
    patchRegion(els.headWrap, buildHeadAndTabsHtml(copy));
    patchRegion(els.evidence, buildEvidenceHtml(copy));
    patchRegion(els.summaryWrap, buildSummaryHtml(copy));
    renderActions(copy);
  }

  async function runCommand(kind, command, onSuccess) {
    if (isBusy()) return;
    ui.submitting = kind;
    render();
    try {
      const ok = await safeApi.run(command);
      if (ok && typeof onSuccess === 'function') {
        onSuccess();
      }
    } catch {
      // Host owns error display via update({ error }); prevent unhandled rejection.
    } finally {
      ui.submitting = '';
      render();
    }
  }

  function focusSelector(selector) {
    const el = root.querySelector(selector);
    if (el && !el.disabled) el.focus({ preventScroll: true });
  }

  // Event delegation on root
  root.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-rv-a]');
    if (!btn || btn.disabled) return;
    const action = btn.dataset.rvA;
    if (!action) return;

    if (action === 'menu') {
      ui.menuOpen = true;
      render();
      focusSelector('[data-rv-focus="hide-aside"]');
      return;
    }
    if (action === 'hide') {
      ui.menuOpen = false;
      render();
      focusSelector('[data-rv-focus="open-menu"]');
      return;
    }

    // Any other click closes mobile drawer
    if (ui.menuOpen) ui.menuOpen = false;

    if (action.startsWith('go:')) {
      safeApi.go(action.slice(3));
      render();
      return;
    }
    if (action === 'refresh') {
      safeApi.refresh();
      if (ui.tab === 'code' && featureDiffKey(state.feature)) {
        ensureDiff(true);
      }
      render();
      return;
    }
    if (action === 'reload-diff') {
      ensureDiff(true);
      return;
    }
    if (action === 'focus-review') {
      render();
      return;
    }
    if (action.startsWith('approval:')) {
      const idx = Number(action.slice('approval:'.length));
      const item = state.approvals?.[idx];
      if (item && typeof item.open === 'function') item.open();
      render();
      return;
    }
    if (action.startsWith('tab:')) {
      const nextTab = action.slice(4);
      if (['view', 'code', 'tests'].includes(nextTab)) {
        ui.tab = nextTab;
        if (nextTab === 'code') ensureDiff(false);
        render();
        focusSelector(`[data-rv-focus="tab-${nextTab}"]`);
      }
      return;
    }
    if (action === 'toggle-slide') {
      ui.slide = !ui.slide;
      render();
      focusSelector('[data-rv-focus="toggle-slide"]');
      return;
    }
    if (action === 'side:before' || action === 'side:after') {
      ui.narrowSide = action.slice(5);
      render();
      focusSelector(`[data-rv-focus="side-${ui.narrowSide}"]`);
      return;
    }
    if (action.startsWith('file:')) {
      const val = action.slice(5);
      ui.tab = 'code';
      if (val === 'all') {
        ui.selectedFile = 'all';
      } else {
        const idx = Number(val);
        const files = getFileList();
        ui.selectedFile = files[idx]?.path || 'all';
      }
      ensureDiff(false);
      render();
      return;
    }
    if (action === 'prev-file' || action === 'next-file') {
      const files = getFileList();
      if (files.length > 1) {
        const cur = ui.selectedFile === 'all' ? -1 : files.findIndex((file) => file.path === ui.selectedFile);
        const nextIdx =
          action === 'prev-file'
            ? cur <= 0
              ? 0
              : cur - 1
            : cur < 0
              ? 0
              : Math.min(files.length - 1, cur + 1);
        ui.selectedFile = files[nextIdx].path;
        render();
      }
      return;
    }
    if (action.startsWith('expand:')) {
      ui.expandedFiles.add(action.slice('expand:'.length));
      render();
      return;
    }
    if (action === 'open-request') {
      const card = btn.dataset.rvCard || '';
      if (!card || state.feature?.status !== 'ready' || state.feature?.card !== card) return;
      ui.form = 'request';
      ui.formCard = card;
      ui.cardInvalidated = false;
      render();
      focusSelector('#rv-feedback');
      els.actionsWrap.scrollIntoView({ block: 'nearest' });
      return;
    }
    if (action === 'open-cancel') {
      ui.form = 'cancel';
      ui.formCard = state.feature?.card || '';
      ui.cardInvalidated = false;
      render();
      focusSelector('[data-rv-focus="form-cancel"]');
      els.actionsWrap.scrollIntoView({ block: 'nearest' });
      return;
    }
    if (action === 'form-cancel') {
      const prevForm = ui.form;
      ui.form = '';
      ui.formCard = '';
      render();
      focusSelector(prevForm === 'request' ? '[data-rv-focus="open-request"]' : '[data-rv-focus="open-cancel"]');
      return;
    }
    if (action === 'approve-now') {
      const f = state.feature;
      const card = btn.dataset.rvCard || '';
      if (!f || f.status !== 'ready' || !card || f.card !== card || f.checks?.ok !== true) return;
      ui.cardInvalidated = false;
      runCommand('approve', `/feature approve ${card}`, () => {
        ui.form = '';
        ui.formCard = '';
      });
      return;
    }
    if (action === 'submit-reject') {
      const f = state.feature;
      const card = btn.dataset.rvCard || '';
      const reason = ui.draft.trim();
      if (!f || f.status !== 'ready' || !card || !ui.formCard || card !== ui.formCard || f.card !== ui.formCard || !reason) {
        if (ui.form === 'request' && ui.formCard && f?.card !== ui.formCard) {
          ui.form = '';
          ui.formCard = '';
          ui.cardInvalidated = true;
          render();
        }
        return;
      }
      ui.cardInvalidated = false;
      runCommand('reject', `/feature reject ${card} ${reason}`, () => {
        ui.draft = '';
        ui.form = '';
        ui.formCard = '';
      });
      return;
    }
    if (action === 'confirm-cancel') {
      const id = state.feature?.id;
      if (!id || ['merged', 'cancelled'].includes(state.feature.status)) return;
      ui.cardInvalidated = false;
      runCommand('cancel', `/feature cancel ${id}`, () => {
        ui.form = '';
        ui.formCard = '';
      });
    }
  });

  root.addEventListener('input', (e) => {
    const target = e.target;
    if (target.classList?.contains('rv-slider')) {
      ui.cut = Number(target.value);
      target.parentElement?.style.setProperty('--rv-cut', `${ui.cut}%`);
      return;
    }
    if (target.id === 'rv-feedback') {
      ui.draft = target.value;
      ui.draftFeatureId = state.feature?.id ?? null;
      const submitBtn = els.actionsWrap.querySelector('[data-rv-a="submit-reject"]');
      if (submitBtn) submitBtn.disabled = isBusy() || !ui.draft.trim();
    }
  });

  document.addEventListener('keydown', (e) => {
    if (!state.active || root.hidden || e.isComposing) return;
    if (e.key === 'Escape') {
      if (ui.menuOpen) {
        e.preventDefault();
        ui.menuOpen = false;
        render();
        focusSelector('[data-rv-focus="open-menu"]');
      } else if (ui.form && !ui.submitting) {
        e.preventDefault();
        const prev = ui.form;
        ui.form = '';
        ui.formCard = '';
        render();
        focusSelector(prev === 'request' ? '[data-rv-focus="open-request"]' : '[data-rv-focus="open-cancel"]');
      }
      return;
    }
    if (e.target && e.target.id === 'rv-feedback') {
      if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !e.shiftKey) {
        e.preventDefault();
        els.actionsWrap.querySelector('[data-rv-a="submit-reject"]')?.click();
      }
      return;
    }
    if (
      !ui.menuOpen &&
      !ui.form &&
      ui.tab === 'code' &&
      !['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target?.tagName) &&
      !e.altKey &&
      !e.metaKey &&
      !e.ctrlKey
    ) {
      if (e.key === 'ArrowLeft') els.toolbar.querySelector('[data-rv-a="prev-file"]')?.click();
      if (e.key === 'ArrowRight') els.toolbar.querySelector('[data-rv-a="next-file"]')?.click();
    }
  });

  narrowMQ.addEventListener('change', () => {
    if (!narrowMQ.matches && ui.menuOpen) ui.menuOpen = false;
    render();
  });
  singleMQ.addEventListener('change', () => render());

  render();

  return function update(next = {}) {
    const prevFeatureId = state.feature?.id ?? null;
    const prevCard = state.feature?.card ?? '';
    const prevDiffKey = featureDiffKey(state.feature);

    state = {
      feature: next.feature ?? null,
      loading: Boolean(next.loading),
      error: typeof next.error === 'string' ? next.error : '',
      busy: Boolean(next.busy),
      english: Boolean(next.english),
      active: Boolean(next.active),
      approvals: Array.isArray(next.approvals) ? next.approvals : [],
      comparison: next.comparison ?? null,
    };

    const nextFeatureId = state.feature?.id ?? null;
    const nextCard = state.feature?.card ?? '';
    const nextDiffKey = featureDiffKey(state.feature);

    if (nextFeatureId !== prevFeatureId) {
      ui.form = '';
      ui.formCard = '';
      ui.cardInvalidated = false;
      if (nextFeatureId && ui.draftFeatureId && nextFeatureId !== ui.draftFeatureId) {
        ui.draft = '';
        ui.draftFeatureId = null;
      } else if (!nextFeatureId && !state.error) {
        ui.draft = '';
        ui.draftFeatureId = null;
      }
      ui.selectedFile = 'all';
      ui.expandedFiles.clear();
    } else if (state.feature) {
      const cardSwapped = Boolean(ui.form && ui.formCard !== nextCard);
      const canReject = state.feature.status === 'ready' && Boolean(nextCard);
      const canCancel = !['merged', 'cancelled'].includes(state.feature.status);
      if (cardSwapped) {
        ui.form = '';
        ui.formCard = '';
        if (nextCard && prevCard && nextCard !== prevCard) {
          ui.cardInvalidated = true;
          ui.draft = '';
          ui.draftFeatureId = null;
        }
      } else {
        if (ui.form === 'request' && !canReject) {
          ui.form = '';
          ui.formCard = '';
        }
        if (ui.form === 'cancel' && !canCancel) {
          ui.form = '';
          ui.formCard = '';
        }
      }
    } else {
      ui.form = '';
      ui.formCard = '';
      ui.cardInvalidated = false;
    }

    if (nextDiffKey !== prevDiffKey) {
      diffCache.key = '';
      diffCache.loading = false;
      diffCache.error = '';
      diffCache.raw = '';
      diffCache.files = [];
      ui.expandedFiles.clear();
    }

    render();

    if (state.active && ui.tab === 'code' && nextDiffKey) {
      ensureDiff(false);
    }
  };
}
