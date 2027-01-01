const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
const results: Array<{ name: string; pass: boolean; detail?: unknown }> = [];
function check(name: string, pass: boolean, detail?: unknown) {
  results.push({ name, pass: Boolean(pass), detail });
}

async function main() {
  // Minimal DOM before importing live-status (lifecycle listeners attached on subscribe).
  const listeners = new Map<string, Set<(...a: any[]) => void>>();
  const doc: any = {
    hidden: false,
    visibilityState: 'visible',
    documentElement: { dataset: {} as Record<string, string> },
    addEventListener(t: string, cb: any) { listeners.set(t, (listeners.get(t) || new Set()).add(cb)); },
    removeEventListener(t: string, cb: any) { listeners.get(t)?.delete(cb); },
  };
  (globalThis as any).document = doc;
  (globalThis as any).window = {
    addEventListener() {}, removeEventListener() {}, dispatchEvent() { return true; },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  };

  const { LiveStatusStore, computeLiveStatus, liveStatusText, isWorkingLiveStatus } = await import('@WEB@/components/shell/live-status');

  const mkBridge = () => {
    let handler: ((ev: any) => void) | null = null;
    return {
      bridge: { onEvent(cb: (ev: any) => void) { handler = cb; return () => { handler = null; }; } } as any,
      emit(ev: any) { handler?.(ev); },
    };
  };
  const toolMsg = (id: string, createdMs: number, status: string, name: string, summary: string, streaming: boolean) => ({
    id, role: 'assistant', createdAt: new Date(createdMs).toISOString(), streaming,
    parts: [{ type: 'tool', tool: { id: 'tl_' + id, name, status, summary, title: summary } }],
  });
  const userMsg = (id: string, createdMs: number) => ({
    id, role: 'user', createdAt: new Date(createdMs).toISOString(),
    parts: [{ type: 'text', text: 'do ' + id }],
  });

  // 1. Late u1 200ms and 0ms gap after u2: never rolls back u2 in either arrival order of trailing frames.
  for (const gapMs of [200, 0]) {
    const { bridge, emit } = mkBridge();
    const store = new LiveStatusStore(bridge);
    const unsub = store.subscribe(() => {});
    const base = Date.now() - 5000;
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: true, messages: [userMsg('u1', base), toolMsg('a1', base + 10, 'in_progress', 'Bash', 'go test ./...', true)] });
    await sleep(gapMs);
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: true, messages: [userMsg('u1', base), userMsg('u2', base + gapMs), toolMsg('a2', base + gapMs + 5, 'running', 'Read', 'L1_target.go', true)] });
    const afterU2 = liveStatusText(computeLiveStatus({ projectId: 'p1', threadId: 't1', thread: { id: 't1', status: 'working' } as any, signals: store.getSignals('p1', 't1'), baseObservedAt: Date.now() - 10000 }));
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: true, messages: [userMsg('u1', base), toolMsg('a1late', base + 30, 'running', 'Bash', 'go test ./...', true)] });
    const afterLateU1 = liveStatusText(computeLiveStatus({ projectId: 'p1', threadId: 't1', thread: { id: 't1', status: 'working' } as any, signals: store.getSignals('p1', 't1'), baseObservedAt: Date.now() - 10000 }));
    // Also a frame whose last user message is u1 itself (out-of-order tail):
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: true, messages: [userMsg('u1', base), toolMsg('a1late2', base + 40, 'in_progress', 'Bash', 'go test ./...', true)] });
    const afterLateU1Frame = liveStatusText(computeLiveStatus({ projectId: 'p1', threadId: 't1', thread: { id: 't1', status: 'working' } as any, signals: store.getSignals('p1', 't1'), baseObservedAt: Date.now() - 10000 }));
    check('late_u1_never_rolls_back_u2_gap_' + gapMs, afterU2.includes('L1_target') && afterLateU1 === afterU2 && afterLateU1Frame === afterU2, { gapMs, afterU2, afterLateU1, afterLateU1Frame });
    unsub();
  }

  // 2. Late >10s old real-shaped streaming frame after native hide/show clearSignals must not resurrect done.
  {
    const { bridge, emit } = mkBridge();
    const store = new LiveStatusStore(bridge);
    const unsub = store.subscribe(() => {});
    const now = Date.now();
    const uId = 'u_done_real';
    const tDone = now - 60000;
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: false, messages: [userMsg(uId, tDone), toolMsg('a_done_real', tDone + 5000, 'completed', 'Bash', 'old command', false)] });
    // Terminal base: thread done at now-20000.
    const threadDone: any = { id: 't1', status: 'done', updatedAt: new Date(now - 20000).toISOString() };
    const beforeBase = liveStatusText(computeLiveStatus({ projectId: 'p1', threadId: 't1', thread: threadDone, signals: store.getSignals('p1', 't1'), baseObservedAt: now - 15000 }));
    // Simulate native hide -> show lifecycle: clearSignals via store clearSignals private method through reconcile/clearSignals.
    (store as any).clearSignals();
    // Replay real captured streaming frame from turn that started >10s ago (even with turnStart newer than previous since, still <= base updatedAt).
    emit({ type: 'messages', projectId: 'p1', threadId: 't1', streaming: true, messages: [userMsg(uId, tDone), toolMsg('a_stream_old', now - 4000, 'in_progress', 'Bash', 'old bash stream', true)] });
    const s = computeLiveStatus({ projectId: 'p1', threadId: 't1', thread: threadDone, signals: store.getSignals('p1', 't1'), baseObservedAt: Date.now() + 1000 });
    check('late_25s_old_real_stream_after_resume_stays_done', beforeBase === '已完成' && liveStatusText(s) === '已完成' && !isWorkingLiveStatus(s), { beforeBase, after: liveStatusText(s), kind: s.kind });
    unsub();
  }

  // 3. Late assistant-only tool stream without user anchor after clearSignals cannot invent active turn.
  {
    const { bridge, emit } = mkBridge();
    const store = new LiveStatusStore(bridge);
    const unsub = store.subscribe(() => {});
    const now = Date.now();
    emit({ type: 'messages', projectId: 'p1', threadId: 't2', streaming: false, messages: [userMsg('u_done2', now - 40000), toolMsg('a_done2', now - 35000, 'completed', 'Read', 'x.go', false)] });
    (store as any).clearSignals();
    emit({ type: 'messages', projectId: 'p1', threadId: 't2', streaming: true, messages: [toolMsg('partial_only', now - 2000, 'running', 'Bash', 'partial stream', true)] });
    const threadDone: any = { id: 't2', status: 'done', updatedAt: new Date(now - 30000).toISOString() };
    const s = computeLiveStatus({ projectId: 'p1', threadId: 't2', thread: threadDone, signals: store.getSignals('p1', 't2'), baseObservedAt: now - 1000 });
    check('assistant_only_partial_after_resume_no_resurrection', liveStatusText(s) === '已完成' && !isWorkingLiveStatus(s), { label: liveStatusText(s), kind: s.kind });
    unsub();
  }

  // 4. Late old pending_approval with streaming=true after resume cannot resurrect approval.
  {
    const { bridge, emit } = mkBridge();
    const store = new LiveStatusStore(bridge);
    const unsub = store.subscribe(() => {});
    const now = Date.now();
    emit({ type: 'messages', projectId: 'p1', threadId: 't3', streaming: false, messages: [userMsg('u_appr_done', now - 45000), toolMsg('a_ok', now - 40000, 'completed', 'Bash', 'ls', false)] });
    (store as any).clearSignals();
    emit({ type: 'messages', projectId: 'p1', threadId: 't3', streaming: true, messages: [userMsg('u_appr_done', now - 45000), toolMsg('a_appr_old', now - 39900, 'pending_approval', 'Bash', 'rm -rf build', true)] });
    const threadDone: any = { id: 't3', status: 'done', updatedAt: new Date(now - 30000).toISOString() };
    const s = computeLiveStatus({ projectId: 'p1', threadId: 't3', thread: threadDone, inbox: [], signals: store.getSignals('p1', 't3'), baseObservedAt: now - 1000 });
    check('late_old_pending_approval_after_resume_does_not_resurrect', s.kind !== 'approval' && liveStatusText(s) !== '等待批准' && liveStatusText(s) === '已完成', { label: liveStatusText(s), kind: s.kind });
    unsub();
  }

  // 5. Genuine newer turn still surfaces over stale base (guard against over-blocking real turns).
  {
    const { bridge, emit } = mkBridge();
    const store = new LiveStatusStore(bridge);
    const unsub = store.subscribe(() => {});
    const now = Date.now();
    emit({ type: 'messages', projectId: 'p1', threadId: 't4', streaming: true, messages: [userMsg('u_new', now), toolMsg('a_new', now + 2, 'running', 'Read', 'fresh.go', true)] });
    const staleBase: any = { id: 't4', status: 'done', updatedAt: new Date(now - 15000).toISOString() };
    const s = computeLiveStatus({ projectId: 'p1', threadId: 't4', thread: staleBase, signals: store.getSignals('p1', 't4'), baseObservedAt: now - 15000 });
    check('genuine_new_turn_still_shows_working_over_stale_done_base', isWorkingLiveStatus(s), { label: liveStatusText(s), kind: s.kind });
    unsub();
  }


  // 6. Message merge preserves same-text distinct IDs, repeated same-path tool calls, optimistic and pagination merge.
  {
    const { mergeChatMessages } = await import('@WEB@/components/chat/messageMerge');
    const tNow = new Date().toISOString();
    const prev = [
      { id: 'srv1', role: 'user', createdAt: tNow, parts: [{ type: 'text', text: '同样文本' }] },
      { id: 'local-opt1', role: 'user', createdAt: tNow, parts: [{ type: 'text', text: '刚发出的乐观消息' }] },
    ] as any[];
    const inc = [
      { id: 'srv1', role: 'user', createdAt: tNow, parts: [{ type: 'text', text: '同样文本' }] },
      { id: 'srv2', role: 'user', createdAt: new Date(Date.now() + 1).toISOString(), parts: [{ type: 'text', text: '同样文本' }] },
      { id: 'as1', role: 'assistant', createdAt: new Date(Date.now() + 2).toISOString(), parts: [{ type: 'tool', tool: { id: 'tA', name: 'Read', filePath: '/src/a.ts', status: 'completed' } }, { type: 'tool', tool: { id: 'tB', name: 'Read', filePath: '/src/a.ts', status: 'completed' } }] },
    ] as any[];
    const merged = mergeChatMessages(prev, inc, { replaceAll: true });
    const sameTextUsers = merged.filter((x: any) => x.role === 'user' && x.parts?.[0]?.text === '同样文本').length;
    const toolCount = (merged.find((x: any) => x.id === 'as1')?.parts || []).length;
    const optKept = merged.some((x: any) => x.id === 'local-opt1');
    check('merge_keeps_same_text_distinct_ids_repeated_tool_and_optimistic', sameTextUsers === 2 && toolCount === 2 && optKept, { ids: merged.map((x: any) => x.id), sameTextUsers, toolCount, optKept });
  }

  console.log(JSON.stringify({ total: results.length, failed: results.filter((r) => !r.pass).length, results }));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
