const results: Array<{ name: string; pass: boolean; detail?: unknown }> = [];
function check(name: string, pass: boolean, detail?: unknown) {
  results.push({ name, pass: Boolean(pass), detail });
}

async function main() {
  const { InboxProtocol, MAX_INLINE_NOTIFICATIONS } = await (async () => {
    const mod = await import('@WEB@/lib/inbox-protocol');
    const hook = await import('@WEB@/components/notify/useInboxNotifier');
    return { InboxProtocol: mod.InboxProtocol, MAX_INLINE_NOTIFICATIONS: hook.MAX_INLINE_NOTIFICATIONS };
  })();
  const item = (id: string, createdAt: string, seq: number) => ({ id, projectId: 'p1', title: 'T' + id, createdAt, inboxSeq: seq, kind: 'approval' } as any);

  // 1. Rewritten CreatedAt on existing items -> 0 fake notifications.
  {
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('A', '2026-01-01T00:00:00Z', 1), item('B', '2026-01-01T00:00:01Z', 2)], inboxEpoch: 'e1', inboxMaxSeq: 2, inboxBaseline: true }, true);
    const r = p.applyPush({ items: [item('A', '2026-03-09T12:00:00Z', 1), item('B', '2026-03-09T12:00:01Z', 2)], inboxEpoch: 'e1', inboxMaxSeq: 2 }, true);
    check('rewritten_createdAt_zero_fake_notifications', r.notify.length === 0, r.notify);
  }

  // 2. Bridge clock 5s slow (CreatedAt 5s in past) -> ID-set/seq detects new item once.
  {
    const now = Date.now();
    const isoOld = new Date(now - 60_000).toISOString();
    const isoSlow = new Date(now - 5_000).toISOString();
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('OLD1', isoOld, 1)], inboxEpoch: 'e1', inboxMaxSeq: 1, inboxBaseline: true }, true);
    const r1 = p.applyPush({ items: [item('OLD1', isoOld, 1), item('NEW1', isoSlow, 2)], inboxEpoch: 'e1', inboxMaxSeq: 2 }, true);
    const r2 = p.applyPush({ items: [item('OLD1', isoOld, 1), item('NEW1', isoSlow, 2)], inboxEpoch: 'e1', inboxMaxSeq: 2 }, true);
    check('slow_bridge_clock_detects_new_item_once_zero_replay', r1.notify.map((i: any) => i.id).join(',') === 'NEW1' && r2.notify.length === 0, { r1: r1.notify, r2: r2.notify });
  }

  // 3. First push before bootstrap with cached same-epoch watermark: only inboxSeq > watermark items.
  {
    const p = new InboxProtocol({ notified: new Set(), cached: { ids: ['A', 'B'], epoch: 'eCache', maxSeq: 5 } });
    const r = p.applyPush({
      items: [item('A', new Date(Date.now() - 5000).toISOString(), 3), item('B', new Date(Date.now() - 4000).toISOString(), 4), item('C', new Date(Date.now() - 9000).toISOString(), 6)],
      inboxEpoch: 'eCache', inboxMaxSeq: 6,
    }, true);
    check('push_before_bootstrap_uses_epoch_and_inboxSeq_not_clock', r.notify.map((i: any) => i.id).join(',') === 'C', r.notify);
  }

  // 4. First push before bootstrap without matching epoch: 0 history pop.
  {
    const p = new InboxProtocol({ notified: new Set(), cached: { ids: ['A'], epoch: 'oldEpoch', maxSeq: 1 } });
    const r = p.applyPush({ items: [item('A', new Date().toISOString(), 1), item('X', new Date().toISOString(), 2)], inboxEpoch: 'newEpoch', inboxMaxSeq: 2 }, true);
    check('mismatched_epoch_first_push_treated_as_baseline_zero_history', r.notify.length === 0, r.notify);
  }

  // 5. Delayed bootstrap started before push cannot regress or replay already-notified items.
  {
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('A', new Date().toISOString(), 1)], inboxEpoch: 'e1', inboxMaxSeq: 1, inboxBaseline: true }, true);
    const revAtStart = p.currentRevision();
    const pushOut = p.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2)], inboxEpoch: 'e1', inboxMaxSeq: 2 }, true);
    const bootOut = p.applyBootstrap([item('A', new Date().toISOString(), 1)], { epoch: 'e1', maxSeq: 1 }, revAtStart, true);
    const nextPush = p.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2), item('C', new Date().toISOString(), 3)], inboxEpoch: 'e1', inboxMaxSeq: 3 }, true);
    check('stale_bootstrap_rejected_no_regression_no_replay', pushOut.notify.length === 1 && bootOut.accepted === false && nextPush.notify.map((i: any) => i.id).join(',') === 'C', { bootAccepted: bootOut.accepted });
  }

  // 6. Reconnect baseline frame: 0 replay even if items changed while disconnected; subsequent new item notifies once.
  {
    const notified = new Set<string>();
    const p1 = new InboxProtocol({ notified });
    p1.applyPush({ items: [item('A', new Date().toISOString(), 1)], inboxEpoch: 'e1', inboxMaxSeq: 1, inboxBaseline: true }, true);
    p1.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2)], inboxEpoch: 'e1', inboxMaxSeq: 2 }, true);
    // Simulated StrictMode remount with new protocol instance sharing bridge notified set and cached watermark:
    const p2 = new InboxProtocol({ notified, cached: { ids: ['A', 'B'], epoch: 'e1', maxSeq: 2 } });
    const base2 = p2.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2), item('C_while_disconnected', new Date().toISOString(), 3)], inboxEpoch: 'e1', inboxMaxSeq: 3, inboxBaseline: true }, true);
    const dupOld = p2.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2), item('C_while_disconnected', new Date().toISOString(), 3)], inboxEpoch: 'e1', inboxMaxSeq: 3 }, true);
    const fresh = p2.applyPush({ items: [item('A', new Date().toISOString(), 1), item('B', new Date().toISOString(), 2), item('C_while_disconnected', new Date().toISOString(), 3), item('D_after_reconnect', new Date().toISOString(), 4)], inboxEpoch: 'e1', inboxMaxSeq: 4 }, true);
    check('reconnect_and_strictmode_zero_replay_new_item_once', base2.notify.length === 0 && dupOld.notify.length === 0 && fresh.notify.map((i: any) => i.id).join(',') === 'D_after_reconnect', { fresh: fresh.notify });
  }

  // 7. Default off / unauthorized (canNotify=false): zero notifications even for burst; no retro-pop later.
  {
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('A', new Date().toISOString(), 1)], inboxEpoch: 'e1', inboxMaxSeq: 1, inboxBaseline: true }, true);
    const burst = Array.from({ length: 20 }, (_, i) => item('N' + i, new Date().toISOString(), i + 2));
    const offPush = p.applyPush({ items: [item('A', new Date().toISOString(), 1), ...burst], inboxEpoch: 'e1', inboxMaxSeq: 21 }, false);
    const laterSame = p.applyPush({ items: [item('A', new Date().toISOString(), 1), ...burst], inboxEpoch: 'e1', inboxMaxSeq: 21 }, true);
    check('default_off_or_unauthorized_zero_pop_and_no_retro_notify', offPush.notify.length === 0 && laterSame.notify.length === 0 && offPush.notify.length <= MAX_INLINE_NOTIFICATIONS, { off: offPush.notify.length });
  }

  // 8. Enabled+granted burst: candidates delivered once, hook caps summary at MAX_INLINE_NOTIFICATIONS=3.
  {
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('A', new Date().toISOString(), 1)], inboxEpoch: 'e1', inboxMaxSeq: 1, inboxBaseline: true }, true);
    const burst = Array.from({ length: 20 }, (_, i) => item('B' + i, new Date().toISOString(), i + 2));
    const r = p.applyPush({ items: [item('A', new Date().toISOString(), 1), ...burst], inboxEpoch: 'e1', inboxMaxSeq: 21 }, true);
    check('burst_delivered_once_with_summary_cap_constant', r.notify.length === 20 && MAX_INLINE_NOTIFICATIONS === 3, { count: r.notify.length, cap: MAX_INLINE_NOTIFICATIONS });
  }


  // 9. Fresh HTTP bootstrap started AFTER stream baseline must not overwrite stream prevIds.
  {
    const p = new InboxProtocol({ notified: new Set() });
    p.applyPush({ items: [item('A', '2026-01-01T00:00:00Z', 1), item('B', '2026-01-01T00:00:01Z', 2)], inboxEpoch: 'eS', inboxMaxSeq: 2, inboxBaseline: true }, true);
    const freshRev = p.currentRevision(); // bootstrap started AFTER baseline applied
    const bootLate = p.applyBootstrap([], { epoch: 'eS', maxSeq: 0 }, freshRev, true);
    const pushNext = p.applyPush({ items: [item('A', '2026-01-01T00:00:00Z', 1), item('B', '2026-01-01T00:00:01Z', 2), item('C', '2026-01-01T00:00:03Z', 3)], inboxEpoch: 'eS', inboxMaxSeq: 3 }, true);
    check('post_stream_http_bootstrap_cannot_overwrite_stream_baseline', bootLate.accepted === false && pushNext.notify.map((i) => i.id).join(',') === 'C', { bootAccepted: bootLate.accepted, notified: pushNext.notify.map((i) => i.id) });
  }

  console.log(JSON.stringify({ total: results.length, failed: results.filter((r) => !r.pass).length, results }));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
