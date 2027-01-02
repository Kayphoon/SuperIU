import * as React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import {
  LiveStatusStore,
  computeLiveStatus,
  isWorkingLiveStatus,
  liveStatusText,
  useLiveStatus,
} from '@WEB@/components/shell/live-status';
import { WorkingStrip } from '@WEB@/components/chat/WorkingStrip';
import { statusLabel } from '@WEB@/components/shell/AgentIcon';
import { diffNewInbox, partitionUninitializedInbox } from '@WEB@/components/notify/useInboxNotifier';
import type { ApiBridge, ChatMessage, InboxItem, WorkerThread } from '@WEB@/api/types';

const results: Array<{ name: string; pass: boolean; detail?: unknown }> = [];
function check(name: string, pass: boolean, detail?: unknown) {
  results.push({ name, pass: Boolean(pass), detail });
}

let pushHandler: ((ev: any) => void) | null = null;
let onEventSubCount = 0;
const fakeBridge = {
  onEvent(cb: (ev: any) => void) {
    onEventSubCount += 1;
    pushHandler = cb;
    return () => {
      if (pushHandler === cb) pushHandler = null;
    };
  },
} as unknown as ApiBridge;

// Capture store from the real useLiveStatus hook; ensure multiple subscribers share one store.
let store: LiveStatusStore | null = null;
function Probe() {
  store = useLiveStatus(fakeBridge);
  return null;
}
const s1 = renderToStaticMarkup(<Probe />);
void s1;
const storeA = store!;
renderToStaticMarkup(<Probe />);
const storeB = store!;
check('shared_store_singleton_per_bridge', storeA === storeB, { same: storeA === storeB });
const unsub1 = storeA.subscribe(() => {});
const unsub2 = storeA.subscribe(() => {});
check('single_bridge_onEvent_subscription_shared', onEventSubCount === 1, { onEventSubCount });
unsub2();

function mkWorker(id: string, projectId: string, status: WorkerThread['status'], extra?: Partial<WorkerThread>): WorkerThread {
  return {
    id,
    projectId,
    title: 'W-' + id,
    agent: 'pi',
    status,
    updatedAt: new Date(Date.now() - 10_000).toISOString(),
    ...extra,
  } as WorkerThread;
}
function toolPart(name: string, status: string, filePath?: string, summary?: string) {
  return { type: 'tool', tool: { name, status, filePath, summary: summary ?? name, title: name } } as any;
}
function msg(id: string, role: 'user' | 'assistant', parts: any[], offsetMs = 0, streaming?: boolean): ChatMessage {
  return {
    id,
    role,
    createdAt: new Date(Date.now() + offsetMs).toISOString(),
    parts,
    ...(streaming !== undefined ? { streaming } : {}),
  } as ChatMessage;
}
function push(projectId: string, threadId: string | undefined, streaming: boolean, messages: ChatMessage[]) {
  pushHandler?.({ type: 'messages', projectId, threadId, streaming, messages });
}
function derive(w: WorkerThread, bootAt: number, inbox?: InboxItem[]) {
  const pid = w.projectId;
  const sig = storeA.getSignals(pid, w.id);
  return computeLiveStatus({
    projectId: pid,
    threadId: w.id,
    thread: w,
    inbox,
    signals: sig,
    baseObservedAt: bootAt,
  });
}
function strip(workers: WorkerThread[], projectId: string, inbox?: InboxItem[], bootAt?: number, project?: any) {
  return renderToStaticMarkup(
    <WorkingStrip workers={workers} projectId={projectId} bridge={fakeBridge} inbox={inbox} baseObservedAt={bootAt} project={project} />,
  );
}
function leftAndRightText(w: WorkerThread, bootAt: number) {
  // Rails render liveStatusText(computeLiveStatus(...)) with project/thread/inbox from the same bridge snapshot.
  const s = computeLiveStatus({ projectId: w.projectId, threadId: w.id, thread: w, signals: storeA.getSignals(w.projectId, w.id), baseObservedAt: bootAt });
  return liveStatusText(s);
}

// 1. Order 1: messages streaming first, old bootstrap still done.
{
  const wOld = mkWorker('o1', 'pA', 'done', { lastNote: '改 prev_old.ts' });
  const bootAt = Date.now() - 20;
  push('pA', 'o1', true, [
    msg('u-o1', 'user', [{ type: 'text', text: '新一轮改文件' }], 0),
    msg('a-o1', 'assistant', [toolPart('Edit', 'running', '/x/new_file.ts')], 5, true),
  ]);
  const left = leftAndRightText(wOld, bootAt);
  const sig = storeA.getSignals('pA', 'o1')!;
  const right = liveStatusText(computeLiveStatus({ projectId: 'pA', threadId: 'o1', thread: wOld, signals: sig, baseObservedAt: bootAt }));
  const html = strip([wOld], 'pA', undefined, bootAt);
  const chipMatch = html.includes('siu-worker-chip-note') && html.includes(left);
  check('order1_stream_before_base_three_identical_and_chip_present', left.includes('正在修改代码') && left === right && chipMatch, { left, right, html: html.slice(0, 180) });

  // Old snapshot prune attempt must NOT delete new signals.
  storeA.reconcile('pA', 'o1', 'done', bootAt);
  const afterOldPrune = leftAndRightText(wOld, bootAt);
  check('order1_stale_snapshot_reconcile_preserves_new_signals', afterOldPrune === left, { afterOldPrune });
}

// 2. Order 2: bootstrap status=working arrives first, then signals; both converge identically.
{
  const wWorking = mkWorker('o2', 'pA', 'working', { lastNote: '读 old.txt' });
  const bootAt = Date.now();
  const beforeSig = computeLiveStatus({ projectId: 'pA', threadId: 'o2', thread: wWorking, baseObservedAt: bootAt });
  push('pA', 'o2', true, [
    msg('u-o2', 'user', [{ type: 'text', text: '跑测试' }], 0),
    msg('a-o2', 'assistant', [toolPart('Bash', 'running', undefined, 'go test ./...')], 5, true),
  ]);
  const l = leftAndRightText(wWorking, bootAt);
  const html = strip([wWorking], 'pA', undefined, bootAt);
  check('order2_base_working_then_signals_converge', beforeSig.kind === 'reading' && l.startsWith('运行测试') && html.includes(l), { before: liveStatusText(beforeSig), after: l });
  // Fresh bootstrap after signals arrives still working -> prune does not break; then terminal settle drops cleanly.
  push('pA', 'o2', false, [
    msg('u-o2', 'user', [{ type: 'text', text: '跑测试' }], -5000),
    msg('a-o2', 'assistant', [toolPart('Bash', 'done', undefined, 'go test ./...'), { type: 'text', text: 'ok' }], 0),
  ]);
  const doneW = { ...wWorking, status: 'done' as const, updatedAt: new Date(Date.now()).toISOString() };
  const afterDoneLive = derive(doneW, Date.now() + 10);
  check('order2_terminal_after_nonstreaming_shows_done_and_hides_chip', afterDoneLive.kind === 'done' && !strip([doneW], 'pA', undefined, Date.now() + 10).includes('siu-worker-chip'), { after: liveStatusText(afterDoneLive) });
  storeA.reconcile('pA', 'o2', 'done', Date.now() + 1000);
  check('terminal_reconcile_cleans_inactive_signals', storeA.getSignals('pA', 'o2') === undefined, { sig: !!storeA.getSignals('pA', 'o2') });
}

// 3. Late old-turn stream cannot resurrect terminal; newer turn protected from stragglers.
{
  const wLate = mkWorker('late', 'pA', 'done', { updatedAt: new Date(Date.now() + 100).toISOString() });
  const uTime = new Date(Date.now() - 3000).toISOString();
  const mUser = { id: 'u-late', role: 'user', createdAt: uTime, parts: [{ type: 'text', text: '上一轮' }] } as ChatMessage;
  push('pA', 'late', false, [mUser, msg('a-late', 'assistant', [toolPart('Edit', 'done', 'a.ts')], -2000)]);
  push('pA', 'late', true, [mUser, msg('a-late-2', 'assistant', [toolPart('Edit', 'running', 'a.ts')], -100, true)]);
  const afterLate = computeLiveStatus({ projectId: 'pA', threadId: 'late', thread: wLate, signals: storeA.getSignals('pA', 'late'), baseObservedAt: Date.now() + 10 });
  const afterLateUnknown = computeLiveStatus({ projectId: 'pA', threadId: 'late', thread: { ...wLate, status: 'unknown' }, signals: storeA.getSignals('pA', 'late'), baseObservedAt: Date.now() + 10 });
  check('late_stream_for_ended_turn_never_resurrects_done_or_unknown', afterLate.kind === 'done' && afterLateUnknown.kind === 'unknown' && isWorkingLiveStatus(afterLate) === false && isWorkingLiveStatus(afterLateUnknown) === false, { done: afterLate.kind, unknown: afterLateUnknown.kind });

  // New turn running, older turn straggler arrives.
  push('pA', 'late', true, [
    { ...msg('u-newer', 'user', [{ type: 'text', text: '新轮' }], 0), createdAt: new Date().toISOString() },
    msg('a-newer', 'assistant', [toolPart('Read', 'running', 'cur.ts')], 5, true),
  ]);
  push('pA', 'late', true, [
    { ...msg('u-ancient', 'user', [{ type: 'text', text: '更老' }], -120_000), createdAt: new Date(Date.now() - 120_000).toISOString() },
    msg('a-anc', 'assistant', [toolPart('Bash', 'running', undefined, 'pytest old')], -119_000, true),
  ]);
  check('newer_turn_not_overwritten_by_older_streaming_straggler', liveStatusText(derive({ ...wLate, status: 'working' }, Date.now() - 50)).includes('正在阅读文件'), liveStatusText(derive({ ...wLate, status: 'working' }, Date.now() - 50)));
}

// 4. Cross-project same threadId: no cross-talk and unique chip keys.
{
  const wA = mkWorker('shared-tid', 'projX', 'done');
  const wB = mkWorker('shared-tid', 'projY', 'done');
  push('projX', 'shared-tid', true, [
    msg('ux', 'user', [{ type: 'text', text: 'X' }], 0),
    msg('ax', 'assistant', [toolPart('Edit', 'running', 'x.ts')], 5, true),
  ]);
  const liveA = derive(wA, Date.now() - 10);
  const liveB = derive(wB, Date.now() - 10);
  check('cross_project_same_threadId_isolated', liveA.kind === 'editing' && liveB.kind === 'done' && !isWorkingLiveStatus(liveB), { a: liveStatusText(liveA), b: liveStatusText(liveB) });

  // Both projects have active workers with same id -> WorkingStrip renders both chips without key collision.
  push('projY', 'shared-tid', true, [
    msg('uy', 'user', [{ type: 'text', text: 'Y' }], 0),
    msg('ay', 'assistant', [toolPart('Bash', 'running', undefined, 'npm test')], 5, true),
  ]);
  const errs: string[] = [];
  const origErr = console.error;
  console.error = (...args: any[]) => { errs.push(String(args[0])); };
  const htmlBoth = renderToStaticMarkup(
    <WorkingStrip workers={[{ ...wA, title: 'WA' }, { ...wB, title: 'WB' }]} projectId="projX" bridge={fakeBridge} baseObservedAt={Date.now() - 10} />,
  );
  console.error = origErr;
  check('two_projects_same_threadId_both_chips_render_without_key_collision', htmlBoth.includes('WA') && htmlBoth.includes('WB') && errs.length === 0, { errs, html: htmlBoth.slice(0, 200) });
}

// 5. Approval / needs_input / unknown / idle status and WorkingStrip membership boundaries.
{
  const wAppr = mkWorker('appr', 'pA', 'working', { needsApproval: true });
  push('pA', 'appr', true, [msg('ua', 'user', [{ type: 'text', text: 'q' }], 0), msg('aa', 'assistant', [toolPart('Edit', 'running', 'a.ts')], 5, true)]);
  const sAppr = derive(wAppr, Date.now() - 10);
  const htmlAppr = strip([wAppr], 'pA', undefined, Date.now() - 10);
  check('approval_wins_over_running_signal_and_hides_chip', sAppr.kind === 'approval' && sAppr.label === '等待批准' && sAppr.detail === '在终端处理' && !htmlAppr.includes('siu-worker-chip'), { sAppr });

  const wNeeds = mkWorker('needs', 'pA', 'needs_input');
  check('needs_input_and_terminal_and_unknown_labels_hide_strip', computeLiveStatus({ projectId: 'pA', threadId: 'needs', thread: wNeeds }).label === '待输入' && !strip([wNeeds], 'pA').includes('siu-worker-chip') && liveStatusText(computeLiveStatus({ projectId: 'pA', threadId: 'u', thread: mkWorker('u', 'pA', 'unknown') })) === '未知' && !strip([mkWorker('d', 'pA', 'done')], 'pA').includes('siu-worker-chip'), {});
}

// 6. P2-1 tool finished -> summary state is generic running, not stale lastNote; initial bootstrap still uses lastNote.
{
  const wSum = mkWorker('sum', 'pA', 'working', { lastNote: '运行 pytest stale_test.py' });
  const bootAt = Date.now() - 50;
  // Before signals: bootstrap lastNote fallback works for initial snapshot
  const initial = computeLiveStatus({ projectId: 'pA', threadId: 'sum', thread: wSum, baseObservedAt: bootAt });
  push('pA', 'sum', true, [
    msg('us', 'user', [{ type: 'text', text: '改文件并测试' }], 0),
    msg('as', 'assistant', [toolPart('Bash', 'done', undefined, 'pytest finished_test.py'), { type: 'text', text: '总结中' }], 5, true),
  ]);
  const afterToolDone = computeLiveStatus({ projectId: 'pA', threadId: 'sum', thread: wSum, signals: storeA.getSignals('pA', 'sum'), baseObservedAt: bootAt });
  check('p2_1_initial_lastNote_kept_but_finished_tool_never_claims_stale_test', initial.label === '运行测试' && afterToolDone.label === '运行中' && !afterToolDone.detail, { initial: liveStatusText(initial), after: liveStatusText(afterToolDone) });
}

// 7. Unknown labels always Chinese.
{
  check('unknown_status_labels_chinese', statusLabel('unknown') === '未知' && statusLabel('mystery_english') === '未知' && statusLabel(undefined) === '未知' && statusLabel('done') === '已完成', {
    unknown: statusLabel('unknown'),
    other: statusLabel('mystery_english'),
  });
}

// 8. Pure inbox baseline partition & diff behavior.
{
  const now = Date.now();
  const oldItem = (id: string, age: number, createdAt?: string): InboxItem => ({ id, projectId: 'p', kind: 'approval', title: id, createdAt: createdAt ?? new Date(now - age).toISOString() } as InboxItem);
  const items = [oldItem('old1', 120_000), oldItem('old2', 60_000), oldItem('new1', -10), oldItem('new1', -10)] as InboxItem[];
  const cut = now - 2000;
  const part = partitionUninitializedInbox(items, null, cut);
  const baseIds = new Set(items.map((i) => i.id));
  const laterSame = diffNewInbox(baseIds, [oldItem('old1', 120_000), oldItem('new1', -10)]);
  check('inbox_uninitialized_partition_notifies_only_new_once', part.freshItems.length === 1 && part.freshItems[0].id === 'new1' && part.oldIds.has('old1') && laterSame.length === 0, { fresh: part.freshItems.map((x) => x.id), old: Array.from(part.oldIds) });

  // Missing timestamps with session baseline cache vs no cache
  const noTimeOld = oldItem('noTimeOld', 0, '');
  const partCache = partitionUninitializedInbox([noTimeOld], new Set(['noTimeOld']), cut);
  const partNoCache = partitionUninitializedInbox([noTimeOld], null, cut);
  check('inbox_missing_createdAt_uses_cache_and_never_replays_cached_ids', partCache.freshItems.length === 0 && partNoCache.freshItems.length === 0, { withCache: partCache.freshItems.length, noCache: partNoCache.freshItems.length });
}

// 9. Main conversation (project.leadStatus) same source semantics.
{
  const mainProj: any = { id: 'pm', name: 'MainP', leadStatus: 'idle', leadNeedsApproval: false };
  push('pm', '', true, [
    msg('um1', 'user', [{ type: 'text', text: '主对话新轮' }], 0),
    msg('am1', 'assistant', [toolPart('Read', 'running', 'main.ts')], 5, true),
  ]);
  const mainSig = storeA.getSignals('pm', '');
  const mainLive = computeLiveStatus({ projectId: 'pm', threadId: undefined, project: mainProj, signals: mainSig, baseObservedAt: Date.now() - 20 });
  check('main_chat_fresh_signal_overrides_stale_idle_leadStatus', mainLive.kind === 'reading' && liveStatusText(mainLive).includes('main.ts'), { text: liveStatusText(mainLive) });

  const mainApprProj: any = { id: 'pm', name: 'MainP', leadStatus: 'needs_input', leadNeedsApproval: true };
  const mainAppr = computeLiveStatus({ projectId: 'pm', threadId: undefined, project: mainApprProj, signals: mainSig, baseObservedAt: Date.now() - 20 });
  check('main_chat_needs_input_approval_never_preempted_by_fresh_signal', mainAppr.kind === 'approval' && mainAppr.detail === '在终端处理' && !isWorkingLiveStatus(mainAppr), { text: liveStatusText(mainAppr) });
}

// 10. Redaction: shell secrets never appear in derived status text.
{
  const wSec = mkWorker('sec', 'pA', 'working');
  push('pA', 'sec', true, [
    msg('usec', 'user', [{ type: 'text', text: 'run' }], 0),
    msg('asec', 'assistant', [toolPart('Bash', 'running', undefined, 'TOKEN=supersecret123 pytest -k secret')], 5, true),
  ]);
  const txt = liveStatusText(derive(wSec, Date.now() - 20));
  check('redaction_secret_args_not_in_live_text', !txt.includes('supersecret123') && !txt.includes('TOKEN='), { txt });
}

// 11. Authoritative newer non-working snapshot clears old running tool so it cannot resurface later.
{
  const wOldT = mkWorker('authOld', 'pA', 'working');
  push('pA', 'authOld', true, [
    msg('uaold', 'user', [{ type: 'text', text: '旧轮工具' }], -3000),
    msg('aaold', 'assistant', [toolPart('Read', 'running', 'old_stale.ts')], -2900, true),
  ]);
  // Snapshot requested AFTER those signals started returns done -> drop stale signals.
  const laterFetchAt = Date.now() + 30;
  storeA.reconcile('pA', 'authOld', 'done', laterFetchAt);
  const cleared = storeA.getSignals('pA', 'authOld') === undefined;
  const resumedBase = mkWorker('authOld', 'pA', 'working', { lastNote: '' });
  const afterWorkingAgain = computeLiveStatus({ projectId: 'pA', threadId: 'authOld', thread: resumedBase, signals: storeA.getSignals('pA', 'authOld'), baseObservedAt: laterFetchAt });
  check('authoritative_newer_done_clears_old_running_tool_no_resurface', cleared && afterWorkingAgain.kind === 'running' && afterWorkingAgain.label === '运行中', { cleared, label: liveStatusText(afterWorkingAgain) });
}

// 12. Active turn signals whose receivedAt precede a stale bootstrap fetch are still kept when turnStart > base.updatedAt.
{
  const wLateSig = mkWorker('lateSig', 'pA', 'done', { updatedAt: new Date(Date.now() - 30_000).toISOString() });
  const bootAt1 = Date.now() - 5;
  void bootAt1;
  push('pA', 'lateSig', true, [
    msg('u-ls', 'user', [{ type: 'text', text: 'fresh turn' }], 0),
    msg('a-ls', 'assistant', [toolPart('Edit', 'running', 'fresh.ts')], 5, true),
  ]);
  // Second stale bootstrap fetch started AFTER signal push, returns old done with old updatedAt.
  const laterStaleFetchAt = Date.now() + 20;
  storeA.reconcile('pA', 'lateSig', 'done', laterStaleFetchAt, wLateSig.updatedAt);
  const kept = storeA.getSignals('pA', 'lateSig');
  const stillLive = computeLiveStatus({ projectId: 'pA', threadId: 'lateSig', thread: wLateSig, signals: kept, baseObservedAt: laterStaleFetchAt });
  check('stale_done_snapshot_fetched_after_signal_still_keeps_newer_turn_signals', Boolean(kept) && stillLive.kind === 'editing', { kept: !!kept, kind: stillLive.kind });
}

// 13. Store's first-ever push for a thread with user prompt at tail and streaming=false (sendMessage initial push) activates turn.
{
  push('pNew', 'freshWorker', false, [
    { ...msg('u-tail-first', 'user', [{ type: 'text', text: '首帧非streaming用户提示' }], -30), createdAt: new Date(Date.now() - 30).toISOString() },
  ]);
  const wF = mkWorker('freshWorker', 'pNew', 'done', { lastNote: '改 old_last_note.ts' });
  const liveF = computeLiveStatus({ projectId: 'pNew', threadId: 'freshWorker', thread: wF, signals: storeA.getSignals('pNew', 'freshWorker'), baseObservedAt: Date.now() - 100 });
  const htmlF = strip([wF], 'pNew', undefined, Date.now() - 100);
  check('first_ever_nonstreaming_user_tail_signal_activates_all_three_not_done', liveF.kind === 'running' && liveF.label === '运行中' && htmlF.includes('运行中') && htmlF.includes('siu-worker-chip'), { kind: liveF.kind, text: liveStatusText(liveF) });
}

unsub1();
console.log(JSON.stringify({ total: results.length, failed: results.filter((r) => !r.pass).length, results }));
