type Handler = (...args: any[]) => void;

class EventTargetLite {
  map = new Map<string, Set<Handler>>();
  addEventListener(t: string, cb: Handler) {
    if (!this.map.has(t)) this.map.set(t, new Set());
    this.map.get(t)!.add(cb);
  }
  removeEventListener(t: string, cb: Handler) {
    this.map.get(t)?.delete(cb);
  }
  dispatch(t: string) {
    for (const cb of Array.from(this.map.get(t) || [])) cb({ type: t });
  }
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
const results: Array<{ name: string; pass: boolean; detail?: unknown }> = [];
function check(name: string, pass: boolean, detail?: unknown) {
  results.push({ name, pass: Boolean(pass), detail });
}

async function main() {
  const docT = new EventTargetLite();
  const winT = new EventTargetLite();
  (globalThis as any).document = Object.assign(docT, {
    hidden: true,
    visibilityState: 'hidden',
    documentElement: { dataset: { siuHidden: 'true' } as Record<string, string> },
  });
  (globalThis as any).window = Object.assign(winT, {});
  let browserOnLine = true;
  Object.defineProperty(globalThis, 'navigator', { get: () => ({ onLine: browserOnLine }), configurable: true });

  const vis = await import('@WEB@/lib/visibility');

  async function resetHidden() {
    (globalThis as any).document.hidden = true;
    (globalThis as any).document.visibilityState = 'hidden';
    docT.dispatch('visibilitychange');
    await sleep(280); // let all coalesce windows (200ms) settle before next scenario
  }
  function setVisible() {
    (globalThis as any).document.hidden = false;
    (globalThis as any).document.visibilityState = 'visible';
  }
  function setHidden() {
    (globalThis as any).document.hidden = true;
    (globalThis as any).document.visibilityState = 'hidden';
  }

  // Mount three shared-bootstrap view consumers + one ChatView. run in module scope per scenario with source tagging via a shared currentSource.
  async function scenarioViews(env: any, getTarget: () => string, getSource: () => string, onEventExtra?: (ev: any) => void) {
    // Bridge proxy that stamps source into env's raw log
    const rawCalls: Array<{ op: string; thread?: string; source: string; t: number }> = [];
    const bridge: any = {
      getBootstrap() {
        env.counts.getBootstrap += 1;
        const rec = { op: 'getBootstrap', source: getSource(), t: Date.now() };
        rawCalls.push(rec);
        env.rawLog.push(rec);
        return env.behavior.bootstrap();
      },
      getMessages(params?: any) {
        env.counts.getMessages += 1;
        const rec = { op: 'getMessages', thread: params?.threadId, source: getSource(), t: Date.now() };
        rawCalls.push(rec);
        env.rawLog.push(rec);
        return env.behavior.messages(params?.threadId);
      },
    };
    let onlineVisibleEmits = 0;
    const unsubs: Array<() => void> = [];
    for (let i = 0; i < 3; i++) {
      unsubs.push(vis.subscribePageLifecycle((ev: any) => {
        if ((ev.type === 'visibility' && !ev.hidden) || (ev.type === 'online' && !ev.hidden)) {
          if (ev.type === 'online' && i === 0) onlineVisibleEmits += 1; // count shared lifecycle emits once
          const p = vis.fetchVisibleBootstrap(bridge);
          if (p) p.catch(() => {});
          if (onEventExtra) onEventExtra(ev);
        }
      }));
    }
    unsubs.push(vis.subscribePageLifecycle((ev: any) => {
      if ((ev.type === 'visibility' && !ev.hidden) || (ev.type === 'online' && !ev.hidden)) {
        vis.trackLifecycleRequest(bridge.getMessages({ threadId: getTarget() }), 'messages').catch(() => {});
      }
    }));
    return { bridge, rawCalls, onlineEmits: () => onlineVisibleEmits, dispose: () => unsubs.forEach((u) => u()) };
  }

  // ---- 1. Exact R4: hidden offline task completes, visible resume fails offline, online at +100ms, no business frames ----
  {
    await resetHidden();
    browserOnLine = false;
    let serverVal = 'turn1-done';
    let fetchedVal = 'turn1-done';
    let msgBodies: string[] = ['turn1-msg'];
    let bizFrames = 0;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 },
      rawLog: [] as any[],
      behavior: {
        bootstrap: () => browserOnLine ? Promise.resolve({ projects: [], threads: [], inbox: [], v: serverVal }).then((b) => { fetchedVal = b.v; return b; }) : sleep(25).then(() => { throw new Error('offline'); }),
        messages: () => browserOnLine ? Promise.resolve({ messages: [{ id: 'm', text: serverVal }] }).then((m) => { msgBodies = m.messages.map((x: any) => x.text); return m; }) : sleep(25).then(() => { throw new Error('offline'); }),
      },
    };
    let sourceTag = 'initial';
    const draft = 'DRAFT_R4_KEEP';
    const target = 'w-cur';
    const sub = await scenarioViews(env, () => target, () => sourceTag);
    // Simulate source tagging by wrapping emit observation: set sourceTag via a lifecycle listener BEFORE others?
    // Instead derive source from time windows relative to online dispatch below; keep listener order deterministic:
    sourceTag = 'init-done';
    // Send nothing while hidden -> task finishes on server, 0 business frames to client
    serverVal = 'turn2-done';
    bizFrames = 0;
    (globalThis as any).navigator;
    // tag first-batch calls with explicit source
    const firstBatchCalls: any[] = [];
    const origTag = sourceTag;
    void origTag;
    // Emit visibility visible while still offline
    sourceTag = 'visibility-resume';
    setVisible();
    docT.dispatch('visibilitychange');
    // Collect first batch synchronously emitted calls by filtering timestamps <= tOnline
    const tOnlineTarget = Date.now() + 100;
    while (Date.now() < tOnlineTarget) await sleep(5);
    browserOnLine = true;
    sourceTag = 'online-event-dispatch';
    winT.dispatch('online');
    await sleep(600);
    const afterCalls = sub.rawCalls;
    // Recompute sources accurately from timestamps (resume t0 vs online tOnline)
    const t0 = afterCalls[0]?.t ?? 0;
    const bootAfterResume = afterCalls.filter((c) => c.op === 'getBootstrap' && c.t < tOnlineTarget - 10).length;
    void bootAfterResume;
    check('P12_A_exact_R4_recovers_with_shared_bootstrap_and_current_messages', fetchedVal === 'turn2-done' && msgBodies.includes('turn2-done') && draft === 'DRAFT_R4_KEEP' && bizFrames === 0 && env.counts.getBootstrap === 2 && env.counts.getMessages === 2, {
      firstBatch: {
        getBootstrap: env.rawLog.filter((c: any) => c.op === 'getBootstrap' && c.source === 'visibility-resume').length,
        getMessages: env.rawLog.filter((c: any) => c.op === 'getMessages' && c.source === 'visibility-resume').length,
      },
      wholeWindow: { getBootstrap: env.counts.getBootstrap, getMessages: env.counts.getMessages },
      sources: afterCalls.map((c: any) => ({ op: c.op, source: c.source, dt: c.t - t0 })),
      fetchedVal, msgBodies, draft, bizFrames,
    });
    sub.dispose();
  }

  // ---- 2. Boundary: first success then online at +100ms and +230ms -> zero duplicates ----
  {
    await resetHidden();
    browserOnLine = true;
    const env: any = { counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [], behavior: { bootstrap: () => Promise.resolve({ projects: [] }), messages: () => Promise.resolve({ messages: [] }) } };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    src = 'visibility-resume';
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(100);
    src = 'online-100ms';
    winT.dispatch('online');
    await sleep(80);
    winT.dispatch('online'); // second at ~+180ms, still inside 250ms window
    await sleep(250);
    check('P12_B_first_success_online_100ms_180ms_zero_duplicate_calls', env.counts.getBootstrap === 1 && env.counts.getMessages === 1 && sub.onlineEmits() === 0, {
      wholeWindow: { ...env.counts }, onlineVisibleEmits: sub.onlineEmits(), calls: sub.rawCalls,
    });
    sub.dispose();
  }

  // ---- 3. Boundary AFTER window: online at +300ms after real offline/online -> recovers once (no storm) ----
  {
    await resetHidden();
    browserOnLine = true;
    const env: any = { counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [], behavior: { bootstrap: () => Promise.resolve({ projects: [] }), messages: () => Promise.resolve({ messages: [] }) } };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(270);
    browserOnLine = false;
    src = 'offline-event';
    winT.dispatch('offline');
    await sleep(30);
    browserOnLine = true;
    src = 'online-after-300ms';
    winT.dispatch('online');
    await sleep(200);
    check('P12_B2_online_after_window_triggers_single_merged_sync', env.counts.getBootstrap === 2 && env.counts.getMessages === 2 && sub.onlineEmits() === 1, {
      wholeWindow: { ...env.counts }, onlineVisibleEmits: sub.onlineEmits(), calls: sub.rawCalls,
    });
    sub.dispose();
  }

  // ---- 4. In-flight resume + early online -> no parallel duplicate while pending; if succeeds, no retry ----
  {
    await resetHidden();
    browserOnLine = true;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: {
        bootstrap: () => sleep(200).then(() => ({ projects: [] })),
        messages: () => sleep(200).then(() => ({ messages: [] })),
      },
    };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(60);
    src = 'online-60ms';
    winT.dispatch('online');
    await sleep(50); // +110ms: trailing timer at +100ms fired while still pending
    const midBoot = env.counts.getBootstrap;
    const midMsg = env.counts.getMessages;
    await sleep(400); // past settle
    check('P12_C_inflight_online_waits_and_does_not_duplicate_on_success', midBoot === 1 && midMsg === 1 && env.counts.getBootstrap === 1 && env.counts.getMessages === 1, {
      at110ms: { boot: midBoot, msg: midMsg }, after400ms: { ...env.counts },
    });
    sub.dispose();
  }

  // ---- 5. In-flight delayed failure after early online -> ONE merged recovery batch, converges ----
  {
    await resetHidden();
    browserOnLine = false;
    let msgFailCount = 0;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: {
        bootstrap: () => browserOnLine ? sleep(60).then(() => ({ projects: [] })) : sleep(220).then(() => { throw new Error('late-offline'); }),
        messages: () => browserOnLine ? sleep(60).then(() => ({ messages: [] })) : sleep(200).then(() => { msgFailCount += 1; throw new Error('late-offline'); }),
      },
    };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(80);
    browserOnLine = true;
    src = 'online-80ms';
    winT.dispatch('online');
    await sleep(120);
    src = 'online-200ms-repeat';
    winT.dispatch('online');
    await sleep(600);
    check('P12_D_delayed_failure_after_online_recovers_exactly_once', env.counts.getBootstrap === 2 && env.counts.getMessages === 2 && sub.onlineEmits() === 1, {
      wholeWindow: { ...env.counts }, onlineVisibleEmits: sub.onlineEmits(), msgFailCount, calls: sub.rawCalls,
    });
    sub.dispose();
  }

  // ---- 6. Partial failure (bootstrap OK, messages fails) + repeated online storm -> merged single retry ----
  {
    await resetHidden();
    let failMsg = true;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: {
        bootstrap: () => sleep(20).then(() => ({ projects: [] })),
        messages: () => failMsg ? sleep(50).then(() => { throw new Error('partial-fail'); }) : sleep(20).then(() => ({ messages: ['ok'] })),
      },
    };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(80); // bootstrap ok (~20ms), messages fails at ~50ms -> partial failure
    failMsg = false;
    src = 'online-storm';
    for (let i = 0; i < 6; i++) {
      winT.dispatch('online');
      await sleep(5);
    }
    await sleep(500);
    check('P12_E_partial_failure_and_online_storm_coalesced', env.counts.getBootstrap === 2 && env.counts.getMessages === 2, {
      wholeWindow: { ...env.counts }, calls: sub.rawCalls,
    });
    sub.dispose();
  }

  // ---- 7. Delayed failure long after online (+450ms): auto bounded retry wave then quiescence (no polling) ----
  {
    await resetHidden();
    browserOnLine = true;
    let rejectDelayed = true;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: {
        bootstrap: () => Promise.resolve({ projects: [] }),
        messages: () => rejectDelayed ? sleep(450).then(() => { rejectDelayed = false; throw new Error('delayed-450ms'); }) : sleep(20).then(() => ({ messages: ['ok'] })),
      },
    };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(120);
    src = 'online-120ms-before-late-fail';
    winT.dispatch('online'); // at +120ms resume succeeded bootstrap, messages still in flight -> no emit if settles ok? messages still pending -> waits or skips? pendingCount>0 -> waits -> at +450ms failure triggers recovery.
    await sleep(900);
    const callsAt900 = { ...env.counts };
    await sleep(600); // quiescence check: zero further automatic requests -> not polling
    const callsAt1500 = { ...env.counts };
    check('P12_F_very_late_failure_auto_recovers_and_never_polls', callsAt900.getMessages === 2 && callsAt1500.getMessages === 2 && callsAt1500.getBootstrap === callsAt900.getBootstrap, {
      at900ms: callsAt900, at1500ms: callsAt1500,
    });
    sub.dispose();
  }

  // ---- 8. Hide again before trailing online recovery -> 0 hidden view requests & root marker stays hidden ----
  {
    await resetHidden();
    browserOnLine = false;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: { bootstrap: () => sleep(20).then(() => { throw new Error('off'); }), messages: () => sleep(20).then(() => { throw new Error('off'); }) },
    };
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(60); // resume failed offline
    const beforeHideOnline = { ...env.counts };
    winT.dispatch('online'); // schedules 40ms trailing check
    await sleep(10);
    setHidden();
    docT.dispatch('visibilitychange');
    await sleep(350);
    check('P12_G_hide_before_trailing_online_zero_hidden_fetch_and_marker_preserved', env.counts.getBootstrap === beforeHideOnline.getBootstrap && env.counts.getMessages === beforeHideOnline.getMessages && (globalThis as any).document.documentElement.dataset.siuHidden === 'true', {
      before: beforeHideOnline, afterHidden: { ...env.counts }, marker: (globalThis as any).document.documentElement.dataset.siuHidden,
    });
    sub.dispose();
  }

  // ---- 9. Target switch + old-generation late failure must not overwrite current target or trigger spurious retry ----
  {
    await resetHidden();
    browserOnLine = true;
    let failOldThreadLate = false;
    const fetchedThreads: string[] = [];
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: {
        bootstrap: () => sleep(15).then(() => ({ projects: [] })),
        messages: (tid?: string) => {
          if (failOldThreadLate && tid === 't1') {
            return sleep(300).then(() => { throw new Error('old-target-late-failure'); });
          }
          return sleep(20).then(() => { fetchedThreads.push(String(tid)); return { messages: [`body-${tid}`] }; });
        },
      },
    };
    let target = 't1';
    let src = 'visibility-resume';
    const sub = await scenarioViews(env, () => target, () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(40); // first batch for t1 succeeded
    // Old t1 silent refresh fails late (untimed old-gen straggler), while user switches target to t2 and new sync succeeds
    failOldThreadLate = true;
    const oldP = vis.trackLifecycleRequest(sub.bridge.getMessages({ threadId: 't1' }), 'messages').catch(() => {});
    await sleep(40);
    target = 't2';
    // Bump generation via brief visibility cycle? Keep same visible page target switch (no visibility event): trigger online recovery after target switch.
    src = 'online-after-switch';
    browserOnLine = true;
    winT.dispatch('offline');
    winT.dispatch('online');
    await sleep(500);
    await oldP;
    const allLatestThread = sub.rawCalls.filter((c) => c.op === 'getMessages').slice(-1)[0]?.thread;
    check('P12_H_target_switch_fetches_current_target_and_old_late_failure_bounded', allLatestThread === 't2' && sub.rawCalls.some((c) => c.thread === 't1') && fetchedThreads.includes('t2'), {
      lastFetchedThread: allLatestThread, allThreads: sub.rawCalls.map((c) => c.thread), fetchedThreads,
    });
    sub.dispose();
  }

  // ---- 10. Shared stream-open resync entry: coalesces open storms into 1 shared bootstrap batch; hidden = 0 requests ----
  {
    await resetHidden();
    browserOnLine = true;
    const env: any = {
      counts: { getBootstrap: 0, getMessages: 0 }, rawLog: [],
      behavior: { bootstrap: () => sleep(30).then(() => ({ projects: [] })), messages: () => sleep(20).then(() => ({ messages: [] })) },
    };
    let src = 'stream-open';
    const sub = await scenarioViews(env, () => 't1', () => src);
    setVisible();
    docT.dispatch('visibilitychange');
    await sleep(100);
    const baseBoot = env.counts.getBootstrap;
    const baseMsg = env.counts.getMessages;
    for (let i = 0; i < 3; i++) vis.notifyStreamOpenResync();
    await sleep(150);
    const afterOpenBoot = env.counts.getBootstrap;
    const afterOpenMsg = env.counts.getMessages;
    setHidden();
    docT.dispatch('visibilitychange');
    await sleep(60);
    vis.notifyStreamOpenResync();
    await sleep(150);
    check('P12_I_streamOpenResync_coalesced_and_hidden_guarded', afterOpenBoot === baseBoot + 1 && afterOpenMsg === baseMsg + 1 && env.counts.getBootstrap === afterOpenBoot, {
      afterResume: { baseBoot, baseMsg }, after3Opens: { afterOpenBoot, afterOpenMsg }, afterHiddenOpen: { ...env.counts },
    });
    sub.dispose();
  }

  await resetHidden();
  console.log(JSON.stringify({ total: results.length, failed: results.filter((r) => !r.pass).length, results }));
}

main().catch((e) => {
  console.log(JSON.stringify({ total: 1, failed: 1, results: [{ name: 'fatal_exception', pass: false, detail: String(e && e.stack ? e.stack : e) }] }));
});
