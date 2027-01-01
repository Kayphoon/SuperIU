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
    hidden: false,
    visibilityState: 'visible',
    documentElement: { dataset: {} as Record<string, string> },
  });
  (globalThis as any).window = Object.assign(winT, {});
  Object.defineProperty(globalThis, 'navigator', { get: () => ({ onLine: true }), configurable: true });

  const { ViewRecovery } = await import('@WEB@/lib/view-recovery');

  // 1. Partial failure: only failed kind retried; other kind never retried.
  {
    let current = 'A';
    const calls: Record<string, number> = { messages: 0, context: 0 };
    const vr = new ViewRecovery({
      delaysMs: [50, 120, 250],
      isTargetCurrent: (kind, tk) => kind === 'messages' && tk === current || kind === 'context',
      onRetry: (kind, tk) => {
        if (kind === 'messages') {
          void vr.run('messages', tk, fetchM).catch(() => {});
        } else if (kind === 'context') {
          void vr.run('context', tk, fetchC).catch(() => {});
        }
      },
    });
    const fetchM = async () => {
      calls.messages += 1;
      if (calls.messages <= 2) throw new Error('502 messages');
      return ['ok'];
    };
    const fetchC = async () => {
      calls.context += 1;
      return { ctx: 1 };
    };
    await vr.run('messages', 'A', fetchM).catch(() => {});
    await vr.run('context', 'A', fetchC).catch(() => {});
    await sleep(420);
    const em = vr.getEntry('messages', 'A');
    const ec = vr.getEntry('context', 'A');
    check('partial_failure_only_failed_kind_retried', calls.messages === 3 && calls.context === 1 && !em?.failed && !ec?.failed, { calls, em, ec });
    // No permanent polling after recovery.
    await sleep(320);
    check('no_polling_after_recovery', calls.messages === 3 && calls.context === 1, { calls });
    vr.dispose();
    void current;
  }

  // 2. Two failures then auto-recover without click/page-switch/online.
  {
    let attempts = 0;
    let recoveredAt = 0;
    const t0 = Date.now();
    const vr = new ViewRecovery({
      delaysMs: [60, 140, 260],
      isTargetCurrent: (_k, tk) => tk === 'B',
      onRetry: (_kind, tk) => {
        void vr.run('messages', tk, task).catch(() => {});
      },
    });
    const task = async () => {
      attempts += 1;
      if (attempts <= 2) throw new Error('502 twice');
      if (!recoveredAt) recoveredAt = Date.now() - t0;
      return 'recovered';
    };
    const p = vr.run('messages', 'B', task).catch(() => 'rejected');
    await p;
    await sleep(400);
    check('recovers_after_two_failures_without_user_action', recoveredAt > 0 && recoveredAt < 380 && attempts === 3 && !vr.getEntry('messages', 'B')?.failed, { attempts, recoveredAt });
    vr.dispose();
  }

  // 3. Persistent failure: bounded retries stop; manual reset recovers.
  {
    let attempts = 0;
    const vr = new ViewRecovery({
      delaysMs: [40, 90, 160],
      isTargetCurrent: () => true,
      onRetry: (_kind, tk) => {
        void vr.run('messages', tk, task).catch(() => {});
      },
    });
    let healthy = false;
    const task = async () => {
      attempts += 1;
      if (!healthy) throw new Error('502 persistent');
      return ['msg'];
    };
    await vr.run('messages', 'S', task).catch(() => {});
    await sleep(650);
    const e1 = vr.getEntry('messages', 'S');
    const afterExhaust = attempts;
    await sleep(400);
    check('persistent_failure_bounded_exhaustion_no_permanent_polling', e1?.exhausted === true && e1?.failed === true && attempts === afterExhaust && attempts === 4, { attempts, e1 });
    healthy = true;
    vr.resetForManual('messages', 'S');
    await vr.run('messages', 'S', task);
    const e2 = vr.getEntry('messages', 'S');
    check('manual_retry_resets_budget_and_clears_failure', !e2?.failed && !e2?.exhausted && attempts === 5, { attempts, e2 });
    vr.dispose();
  }

  // 4. Single-flight coalesces concurrent callers (no parallel duplicate HTTP).
  {
    let taskCalls = 0;
    let maxConcurrent = 0;
    let inflightNow = 0;
    const vr = new ViewRecovery({
      delaysMs: [60, 120],
      isTargetCurrent: () => true,
      onRetry: () => {},
    });
    const slowTask = async () => {
      taskCalls += 1;
      inflightNow += 1;
      maxConcurrent = Math.max(maxConcurrent, inflightNow);
      await sleep(110);
      inflightNow -= 1;
      return 42;
    };
    const rs = await Promise.all([vr.run('messages', 'T', slowTask), vr.run('messages', 'T', slowTask), vr.run('messages', 'T', slowTask), vr.run('messages', 'T', slowTask)]);
    check('concurrent_callers_share_single_flight_request', rs.every((v) => v === 42) && taskCalls === 1 && maxConcurrent === 1, { taskCalls, maxConcurrent });
    vr.dispose();
  }

  // 5. Timer retry never duplicates slow in-flight request.
  {
    let calls = 0;
    let concurrent = 0;
    let maxC = 0;
    const vr = new ViewRecovery({
      delaysMs: [40],
      isTargetCurrent: () => true,
      onRetry: (_k, tk) => {
        void vr.run('messages', tk, slow).catch(() => {});
      },
    });
    const slow = async () => {
      calls += 1;
      concurrent += 1;
      maxC = Math.max(maxC, concurrent);
      await sleep(140);
      concurrent -= 1;
      if (calls === 1) throw new Error('first fails');
      return 'done';
    };
    await vr.run('messages', 'SLOW', slow).catch(() => {});
    await sleep(430);
    check('slow_inflight_not_duplicated_by_retry_timer', calls === 2 && maxC === 1 && !vr.getEntry('messages', 'SLOW')?.failed, { calls, maxC });
    vr.dispose();
  }

  // 6. Old-target late response never marks new target failed or triggers old retry.
  {
    let currentTarget = 'OLD';
    const retries: string[] = [];
    let rejectOld!: (e: Error) => void;
    const vr = new ViewRecovery({
      delaysMs: [40, 80],
      isTargetCurrent: (_k, tk) => tk === currentTarget,
      onRetry: (_kind, tk) => retries.push(tk),
    });
    const oldP = vr.run('messages', 'OLD', () => new Promise((_, rej) => { rejectOld = rej; })).catch(() => {});
    currentTarget = 'NEW';
    vr.cancelTarget('messages', 'OLD');
    await vr.run('messages', 'NEW', async () => ['new']);
    rejectOld(new Error('late 502 for OLD'));
    await oldP;
    await sleep(220);
    check('old_target_late_failure_isolated_from_new_target', retries.length === 0 && !vr.getEntry('messages', 'NEW')?.failed, { retries });
    vr.dispose();
  }

  // 7. Hide cancels scheduled retry timers: zero retries while hidden.
  {
    let calls = 0;
    const doc = (globalThis as any).document;
    const vr = new ViewRecovery({
      delaysMs: [60, 120],
      isTargetCurrent: () => true,
      onRetry: (_k, tk) => {
        void vr.run('messages', tk, task).catch(() => {});
      },
    });
    const task = async () => {
      calls += 1;
      if (calls < 2) throw new Error('502');
      return 'ok';
    };
    await vr.run('messages', 'H', task).catch(() => {});
    // Hide immediately before retry timer at 60ms fires.
    doc.hidden = true;
    doc.visibilityState = 'hidden';
    docT.dispatch('visibilitychange');
    await sleep(260);
    check('hidden_zero_retry_requests', calls === 1, { calls });
    doc.hidden = false;
    doc.visibilityState = 'visible';
    docT.dispatch('visibilitychange');
    await sleep(350); // allow lifecycle visible coalescing to settle
    check('resume_does_not_silently_storm_old_retries', calls <= 3, { calls });
    vr.dispose();
  }

  // 8. Repeated online bursts do not trigger parallel timer retries in ViewRecovery itself.
  {
    let taskCalls = 0;
    const win = (globalThis as any).window;
    const vr = new ViewRecovery({
      delaysMs: [80, 160],
      isTargetCurrent: () => true,
      onRetry: () => {
        // Count onRetry invocations, do not fetch.
        taskCalls += 1;
      },
    });
    await vr.run('messages', 'ON', async () => { throw new Error('fail'); }).catch(() => {});
    for (let i = 0; i < 20; i++) {
      win.dispatch('online');
      await sleep(4);
    }
    await sleep(350);
    // Online itself must not fire parallel bursts of onRetry (at most bounded budget ticks).
    check('online_burst_coalesced_no_parallel_retry_storm', taskCalls <= 2, { taskCalls });
    vr.dispose();
  }


  // 9. Single-flight is scoped per target: different targets are not blocked by old target's slow call.
  {
    let releaseOld!: () => void;
    let newStarted = 0;
    const vr = new ViewRecovery({ delaysMs: [50], isTargetCurrent: () => true, onRetry: () => {} });
    const oldP = vr.run('messages', 'TA', () => new Promise((res) => { releaseOld = () => res('A'); })).catch(() => {});
    await sleep(20);
    await vr.run('messages', 'TB', async () => { newStarted += 1; return 'B'; });
    releaseOld();
    await oldP;
    check('singleflight_scoped_per_target_does_not_block_new_target', newStarted === 1, { newStarted });
    vr.dispose();
  }


  // 10. External automatic callers deferred during cooldown and after exhaustion; online never resets budget.
  {
    const win = (globalThis as any).window;
    let attempts = 0;
    const vr = new ViewRecovery({
      delaysMs: [50, 100],
      isTargetCurrent: () => true,
      onRetry: (_k, tk) => { void vr.run('messages', tk, task).catch(() => {}); },
    });
    const task = async () => { attempts += 1; throw new Error('502'); };
    await vr.run('messages', 'CO', task).catch(() => {});
    // During 50ms cooldown, external auto caller must see shouldDeferExternal = true.
    const deferredInCooldown = vr.shouldDeferExternal('messages', 'CO');
    await sleep(300);
    const exhaustedEntry = vr.getEntry('messages', 'CO');
    const deferredExhausted = vr.shouldDeferExternal('messages', 'CO');
    const beforeOnlineAttempts = attempts;
    win.dispatch('online');
    await sleep(120);
    const afterOnlineEntry = vr.getEntry('messages', 'CO');
    check('cooldown_and_exhaustion_defer_external_and_online_keeps_budget',
      deferredInCooldown && deferredExhausted && exhaustedEntry?.exhausted === true &&
      afterOnlineEntry?.exhausted === true && attempts === beforeOnlineAttempts && attempts === 3,
      { deferredInCooldown, deferredExhausted, attempts, beforeOnlineAttempts, exhaustedEntry, afterOnlineEntry });
    vr.dispose();
  }

  console.log(JSON.stringify({ total: results.length, failed: results.filter((r) => !r.pass).length, results }));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
