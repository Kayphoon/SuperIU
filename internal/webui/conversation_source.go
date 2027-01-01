package webui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/transcript"
)

/* ------------------------------------------------------------------ */
/* Bounded transcript parse cache (mtime+size keyed)                   */
/* ------------------------------------------------------------------ */

type transcriptCacheEntry struct {
	key    string
	parsed []transcript.Message
}

type transcriptCache struct {
	mu    sync.Mutex
	items map[string]transcriptCacheEntry
}

func newTranscriptCache() *transcriptCache {
	return &transcriptCache{items: make(map[string]transcriptCacheEntry)}
}

func (c *transcriptCache) get(key string) ([]transcript.Message, bool) {
	if c == nil {
		return nil, false
	}
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return nil, false
	}
	return e.parsed, true
}

func (c *transcriptCache) put(key string, parsed []transcript.Message) {
	if c == nil {
		return
	}
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Bounded to 32 session files; clear fully when full (simple, O(1) amortized).
	if len(c.items) >= 32 {
		c.items = make(map[string]transcriptCacheEntry, 32)
	}
	c.items[key] = transcriptCacheEntry{key: key, parsed: parsed}
}

/* ------------------------------------------------------------------ */
/* Inbox stable first-seen metadata, monotonic sequence and signature  */
/* ------------------------------------------------------------------ */

type inboxItemMeta struct {
	createdAt string
	seq       uint64
	lastSeen  uint64
}

type inboxTracker struct {
	mu         sync.Mutex
	meta       map[string]inboxItemMeta
	seqNext    uint64
	lruTick    uint64
	epoch      string
	lastIDsSig string
	sigInit    bool
}

func newInboxTracker() *inboxTracker {
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	return &inboxTracker{
		meta:  make(map[string]inboxItemMeta),
		epoch: hex.EncodeToString(raw[:]),
	}
}

func (t *inboxTracker) decorate(item *InboxItem) {
	t.mu.Lock()
	defer t.mu.Unlock()
	m, ok := t.meta[item.ID]
	if !ok {
		t.seqNext++
		m = inboxItemMeta{createdAt: nowISO(), seq: t.seqNext}
	}
	t.lruTick++
	m.lastSeen = t.lruTick
	t.meta[item.ID] = m
	// Bound memory at 512 tracked items; evict oldest last-seen entries.
	if len(t.meta) > 512 {
		type cand struct {
			id   string
			seen uint64
		}
		arr := make([]cand, 0, len(t.meta))
		for id, v := range t.meta {
			arr = append(arr, cand{id: id, seen: v.lastSeen})
		}
		sort.Slice(arr, func(i, j int) bool { return arr[i].seen < arr[j].seen })
		for i := 0; i < 128 && i < len(arr); i++ {
			if _, keep := t.meta[arr[i].id]; keep && arr[i].seen < m.lastSeen {
				delete(t.meta, arr[i].id)
			}
		}
	}
	item.CreatedAt = m.createdAt
	item.InboxSeq = m.seq
}

func (t *inboxTracker) stats() (string, uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.epoch, t.seqNext
}

func (t *inboxTracker) noteIDsSig(items []InboxItem, forceInit bool) (changed bool, epoch string, maxSeq uint64) {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	sort.Strings(ids)
	sig := strings.Join(ids, "\n")
	t.mu.Lock()
	defer t.mu.Unlock()
	epoch, maxSeq = t.epoch, t.seqNext
	if !t.sigInit || forceInit {
		t.sigInit = true
		t.lastIDsSig = sig
		return false, epoch, maxSeq
	}
	if sig != t.lastIDsSig {
		t.lastIDsSig = sig
		return true, epoch, maxSeq
	}
	return false, epoch, maxSeq
}

/* ------------------------------------------------------------------ */
/* RPCBridge shared Inbox collection and SSE baseline/change pushes     */
/* ------------------------------------------------------------------ */

func (b *RPCBridge) rememberSnapshot(resp rpc.Response) {
	if b.inboxTr != nil && resp.State != nil {
		b.rememberInboxSignature(resp)
	}
	b.lastSnapMu.Lock()
	b.lastSnap = resp
	b.hasLastSnap = resp.State != nil
	b.lastSnapMu.Unlock()
}

// rememberInboxSignature initializes the change-push signature on first
// observation of a snapshot (existing items are never announced as new).
func (b *RPCBridge) rememberInboxSignature(resp rpc.Response) {
	if b.inboxTr == nil || resp.State == nil {
		return
	}
	items := b.inboxItemsFromSnapshot(resp)
	if b.inboxTr != nil {
		_, _, _ = b.inboxTr.noteIDsSig(items, false)
	}
}

// inboxItemsFromSnapshot derives structured Ask inbox items from snapshot Live
// data. Terminal-only Pi approvals (live.Ask == nil) never create items here.
func (b *RPCBridge) inboxItemsFromSnapshot(resp rpc.Response) []InboxItem {
	out := []InboxItem{}
	if resp.State == nil {
		return out
	}
	seen := map[string]bool{}
	addItem := func(p *projects.Project, t *projects.Thread, title string, live rpc.Live, eventThreadID string) {
		item, ok := inboxFromLive(p.ID, t, title, live, eventThreadID)
		if !ok || seen[item.ID] {
			return
		}
		if b.inboxTr != nil {
			b.inboxTr.decorate(&item)
		}
		seen[item.ID] = true
		out = append(out, item)
	}
	for i := range resp.State.Projects {
		p := &resp.State.Projects[i]
		mainID := resolveMainThread(p)
		if lt, ok := p.Thread(mainID); ok {
			live := resp.Live[lt.ID]
			addItem(p, &lt, p.Name+" · 主对话", live, "")
		}
		for j := range p.ProjectThreads {
			t := &p.ProjectThreads[j]
			if t.ID == mainID {
				continue
			}
			live := resp.Live[t.ID]
			wt := b.threadFrom(p, t, "", "", live)
			addItem(p, t, wt.Title, live, normalizeEventThreadID(p, wt.ID))
		}
		for fi := range p.Features {
			f := &p.Features[fi]
			for ti := range f.Threads {
				t := &f.Threads[ti]
				if t.ID == mainID {
					continue
				}
				live := resp.Live[t.ID]
				wt := b.threadFrom(p, t, f.ID, f.Title, live)
				addItem(p, t, wt.Title, live, normalizeEventThreadID(p, wt.ID))
			}
		}
	}
	return out
}

// InboxBaselineEvent returns a full current Inbox snapshot used only as the
// initial trusted baseline frame of one SSE connection. Never triggers an RPC
// of its own when a cached snapshot exists.
func (b *RPCBridge) InboxBaselineEvent() PushEvent {
	b.lastSnapMu.RLock()
	snap, has := b.lastSnap, b.hasLastSnap
	b.lastSnapMu.RUnlock()
	if !has {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		if fresh, err := b.snapshot(ctx); err == nil {
			snap, has = fresh, fresh.State != nil
			b.rememberSnapshot(fresh)
		}
		cancel()
	}
	items := b.inboxItemsFromSnapshot(snap)
	if items == nil {
		items = []InboxItem{}
	}
	// Keep change-push signature initialized to what baseline clients see.
	var epoch string
	var maxSeq uint64
	if b.inboxTr != nil {
		_, epoch, maxSeq = b.inboxTr.noteIDsSig(items, false)
	}
	return PushEvent{
		Type:          "inbox",
		Items:         items,
		InboxEpoch:    epoch,
		InboxMaxSeq:   maxSeq,
		InboxBaseline: true,
	}
}

// publishInboxIfChanged pushes a full Inbox payload over SSE only when the set
// of open structured item IDs changed (or force=true after answerInbox).
// Signature changes on item IDs only, so Detail/Reply text churn cannot cause
// duplicate pushes, and pre-existing items never trigger a push on startup.
func (b *RPCBridge) publishInboxIfChanged(resp rpc.Response, force bool) {
	if resp.State == nil || b.inboxTr == nil {
		return
	}
	items := b.inboxItemsFromSnapshot(resp)
	changed, epoch, maxSeq := b.inboxTr.noteIDsSig(items, false)
	if !changed && !force {
		return
	}
	if force && !changed {
		// Explicit answer publish: update stored signature too (noteIDsSig already did).
	}
	b.hub.Publish(PushEvent{
		Type:        "inbox",
		Items:       items,
		InboxEpoch:  epoch,
		InboxMaxSeq: maxSeq,
	})
}

/* ------------------------------------------------------------------ */
/* One shared message source for HTTP recovery and SSE live pushes      */
/* ------------------------------------------------------------------ */

func findThreadPtrInProject(p *projects.Project, id string) *projects.Thread {
	if p == nil || id == "" {
		return nil
	}
	for i := range p.ProjectThreads {
		if p.ProjectThreads[i].ID == id {
			return &p.ProjectThreads[i]
		}
	}
	for fi := range p.Features {
		for ti := range p.Features[fi].Threads {
			if p.Features[fi].Threads[ti].ID == id {
				return &p.Features[fi].Threads[ti]
			}
		}
	}
	return nil
}

// unifiedConversationMessages mirrors GetMessages' source priority so recovery
// (HTTP getMessages) and realtime updates (SSE messages pushes from poll,
// sendMessage, interrupt) always emit the SAME message IDs, parts and order.
// It never merges by text/time/path: distinct message IDs stay distinct.
func (b *RPCBridge) unifiedConversationMessages(
	ctx context.Context,
	snap rpc.Response,
	p *projects.Project,
	thread *projects.Thread,
	projectID, rpcThreadID, model string,
) (msgs []ChatMessage, session string, active *bool, working bool, more bool, err error) {
	liveKey := rpcThreadID
	if thread != nil && thread.ID != "" {
		liveKey = thread.ID
		if session == "" {
			session = strings.TrimSpace(thread.Record)
		}
	}
	live, hasLive := snap.Live[liveKey]
	if hasLive && strings.TrimSpace(live.State) == "" {
		hasLive = false
	}
	working = hasLive && mapLiveStatus(live.State) == "working"
	if hasLive {
		v := working
		active = &v
	}

	if p != nil && thread != nil {
		if tmsgs, ok := b.transcriptMessages(snap, p, thread); ok {
			msgs = tmsgs
			// Deterministic streaming flags: clear all stale flags first so a
			// finished turn never leaves an old message flagged streaming.
			for i := range msgs {
				msgs[i].Streaming = false
			}
			applyStreamingFlags(msgs, working, time.Now())
			if msgs == nil {
				msgs = []ChatMessage{}
			}
			return msgs, session, active, working, false, nil
		}
	}

	// Fallback: RPC messages stream (same conversion and report cards as HTTP GetMessages).
	msgResp, err := b.call(ctx, rpc.Request{Op: "messages", Project: projectID, Thread: rpcThreadID})
	if err != nil {
		return nil, session, active, working, false, err
	}
	msgs = convertMessages(msgResp.Messages, model)
	if p != nil && thread != nil {
		msgs = b.insertBatchCard(msgs, snap, p, thread)
		msgs = b.insertReportCards(msgs, snap, p, thread)
	}
	for i := range msgs {
		msgs[i].Streaming = false
	}
	applyStreamingFlags(msgs, working, time.Now())
	if msgs == nil {
		msgs = []ChatMessage{}
	}
	return msgs, session, active, working, msgResp.More, nil
}
