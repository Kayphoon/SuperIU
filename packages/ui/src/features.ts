import type { FeatureEngine } from '@agent/core';

const help = [
  '/feature new <goal> | <acceptance>',
  '/feature add <id> <goal> | <acceptance>',
  '/feature diff <id>',
  '/feature approve <card>',
  '/feature reject <card> <reason>',
  '/feature cancel <id>'
].join('\n');

/** Both shells use the same explicit, user-initiated commands. No model tool can approve. */
export async function featureCommand(engine: FeatureEngine, command: string, english: boolean) {
  const usage = english ? help : [
    '/feature new 需求 | 验收标准', '/feature add 任务编号 追加要求 | 验收标准',
    '/feature diff 任务编号', '/feature approve 审批号', '/feature reject 审批号 修改意见', '/feature cancel 任务编号'
  ].join('\n');
  const match = /^\/feature(?:\s+(\w+)(?:\s+([\s\S]+))?)?$/.exec(command.trim());
  if (!match) throw new Error(usage);
  const [, action, args = ''] = match;
  const [id, ...rest] = args.split(/\s+/);
  if (action === 'new' || action === 'add') {
    const [goal, ...criteria] = (action === 'new' ? args : args.slice(id.length)).split(/\s+\|\s+/);
    if (!goal.trim()) throw new Error(usage);
    if (action === 'new') engine.create(goal, criteria);
    else engine.add(id, goal, criteria);
  } else if (action === 'approve' && id && !rest.length) {
    engine.decide(id, 'approve');
  } else if (action === 'reject' && rest.length) {
    engine.decide(id, 'reject', rest.join(' '));
  } else if (action === 'cancel' && id && !rest.length) {
    await engine.cancel(id);
  } else if (action === 'diff' && id && !rest.length) {
    return { text: engine.diff(id) || (english ? 'No changes yet.' : '暂时没有改动。') };
  } else if (action && action !== 'status' && action !== 'help') {
    throw new Error(usage);
  }

  const f = engine.snapshot();
  if (!f || action === 'help') return { text: usage };
  const labels = { planning: '组长规划中', running: '执行中', verifying: '检查中', ready: '等待批准',
    stuck: '需要处理', merged: '已合入本地', cancelled: '已取消' };
  const label = english ? f.status : labels[f.status];
  const criteria = f.requests.flatMap(r => r.acceptance);
  const lines = [
    `${label}  ·  ${f.id}  →  ${f.branch}`,
    ...f.requests.map((r, i) => `${i ? '+ ' : ''}${r.goal}${i >= f.planned ? ' …' : ''}`),
    '\n' + (english ? 'Acceptance' : '验收标准'),
    ...criteria.map((item, i) => `A${i + 1}  ${item}`),
    !criteria.length && (english ? 'Workspace checks' : '工作区检查'),
    f.stages.length && '\n' + (english ? `Stages · Lead round ${f.rounds}` : `执行阶段 · 组长第 ${f.rounds} 轮安排`),
    ...f.stages.flatMap(s => [`${s.done.length === s.todos.length ? '✓' : '○'} ${s.name}  ${s.done.length}/${s.todos.length}`, ...(s.findings ?? [])]),
    f.status === 'stuck' && f.error,
    f.status === 'stuck' && (english ? 'Review any changes, then cancel and start again.' : '请核对已有改动，取消任务后重新创建。'),
    f.checks && '\n' + (f.checks.ok ? (english ? 'Checks passed' : '检查通过') : f.checks.output),
    f.card && engine.diff(f.id, true),
    f.status === 'merged' && f.head.slice(0, 12)
  ].filter(Boolean);
  const actions: string[] = [];
  if (!['merged', 'cancelled'].includes(f.status)) {
    if (f.status !== 'stuck') actions.push(`/feature add ${f.id} `);
    if (f.head !== f.base) actions.push(`/feature diff ${f.id}`);
    if (f.card) actions.push(`/feature approve ${f.card}`, `/feature reject ${f.card} `);
    actions.push(`/feature cancel ${f.id}`);
  }
  return { text: lines.join('\n'), actions, id: f.id, status: f.status, label, card: f.card };
}
