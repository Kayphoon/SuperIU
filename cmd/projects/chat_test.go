package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func baseProject() (projects.State, map[string]rpc.Live) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead", At: 1}},
		Features: []projects.Feature{
			{ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
		},
	}}}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1":   {Thread: "t1", State: "working", Step: "读代码"},
	}
	return st, live
}

func TestIMEComposingEnterDoesNotSend(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "说吧", At: 10}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "说吧")

	mustClick(t, tt, "消息草稿")
	tt.Type("先写")
	tt.Compose("zhongwen", 8)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := s.callsOf("send"); len(got) != 0 {
		t.Fatalf("Enter while composing sent %+v", got)
	}
	if !tt.HasText("先写") {
		t.Fatalf("draft lost while composing: %q", tt.Texts())
	}

	// Commit composition and Shift+Enter breaks line without sending.
	tt.Type("中文")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	if got := s.callsOf("send"); len(got) != 0 {
		t.Fatalf("Shift+Enter sent %+v", got)
	}

	// Plain Enter sends committed text.
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "send called", func() bool { return len(s.callsOf("send")) == 1 })
	if got := s.callsOf("send")[0].Text; got != "先写中文\n第二行" {
		t.Errorf("sent %q, want %q", got, "先写中文\n第二行")
	}

	// Also verify "添加任务" input ignores Enter while composing.
	mustClick(t, tt, "添加任务")
	tt.Compose("renwu", 5)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := s.callsOf("send"); len(got) != 1 {
		t.Fatalf("Enter while composing in 添加任务 sent %+v", got)
	}
}

func TestWatchPushKeepsDraftFocusAndScroll(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	var msgs []harness.Message
	for i := range 60 {
		msgs = append(msgs, harness.Message{ID: fmt.Sprintf("m%d", i), Role: "assistant", Text: fmt.Sprintf("历史消息-%02d", i), At: int64(i + 1)})
	}
	s.messages["lead"] = msgs

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "历史消息-59")

	// Scroll up away from the end.
	box, ok := tt.Find("历史消息-59")
	if !ok {
		t.Fatal("missing latest message")
	}
	p := ui.Point{X: box.X + box.W/2, Y: box.Y - 120}
	tt.MoveTo(p)
	for range 30 {
		if tt.HasText("历史消息-30") {
			break
		}
		tt.Scroll(p, 0, -100)
	}
	waitText(t, tt, "回到最新")
	anchorBefore, ok := tt.Find("历史消息-30")
	if !ok {
		t.Fatal("历史消息-30 not visible after scroll")
	}

	// Focus composer and write a draft.
	mustClick(t, tt, "消息草稿")
	tt.Type("保留草稿")
	if !tt.Focused("消息草稿") {
		t.Fatal("composer not focused")
	}

	// Push live updates for another thread and state updates.
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "needs_you", Ask: &harness.Ask{ID: "q", Question: "要改吗？", Options: []harness.Option{{Label: "改"}}}}
		s.state.Projects[0].Features = append(s.state.Projects[0].Features, projects.Feature{
			ID: "f2", Title: "新任务乙", Status: "todo", UpdatedAt: time.Unix(1_000_000, 0).UnixMilli(),
		})
		s.version++
	})
	waitText(t, tt, "新任务乙")

	// Also open and close a task in the right column.
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "返回任务列表")
	mustClick(t, tt, "返回任务列表")
	waitText(t, tt, "新任务乙")

	// Re-verify draft and scroll position (focus was intentionally clicked on task list, so check watch push alone first next).
	if !tt.HasExactText("保留草稿") {
		t.Errorf("draft lost after updates: %q", tt.Texts())
	}
	anchorAfter, ok := tt.Find("历史消息-30")
	if !ok || anchorAfter.Y != anchorBefore.Y {
		t.Errorf("scroll jumped: 历史消息-30 went from Y=%v to Y=%v (ok=%v)", anchorBefore.Y, anchorAfter.Y, ok)
	}

	// Focus composer again and verify watch push alone keeps focus too.
	mustClick(t, tt, "消息草稿")
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "跑测试"}
	})
	waitText(t, tt, "跑测试")
	if !tt.Focused("消息草稿") {
		t.Error("composer lost focus on status push")
	}
	if !tt.HasExactText("保留草稿") {
		t.Error("draft changed on status push")
	}
	anchorFinal, ok := tt.Find("历史消息-30")
	if !ok || anchorFinal.Y != anchorBefore.Y {
		t.Errorf("scroll jumped on status push: Y=%v -> Y=%v (ok=%v)", anchorBefore.Y, anchorFinal.Y, ok)
	}
}

func TestHoldPlaceOnFoldAndLongExpandAndLeftAlign(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	var msgs []harness.Message
	for i := range 25 {
		msgs = append(msgs, harness.Message{ID: fmt.Sprintf("m%d", i), Role: "assistant", Text: fmt.Sprintf("段落 %02d", i), At: int64(i + 1)})
	}
	longBody := strings.Repeat("长内容测试", 700) // > 3000 runes
	msgs = append(msgs,
		harness.Message{ID: "long1", Role: "user", Text: longBody, At: 30},
		harness.Message{ID: "t1", Role: "tool", Kind: "read", Title: "读 a.go", At: 31},
		harness.Message{ID: "t2", Role: "tool", Kind: "result", Text: strings.Repeat("输出行\n", 18), At: 32},
		harness.Message{ID: "t3", Role: "tool", Kind: "run", Title: "跑测试", At: 33},
	)
	s.messages["lead"] = msgs

	tt := openTestUI(t, s, 1360, 860)
	const foldLabel = "读了 1 个文件，跑了 1 条命令"
	waitText(t, tt, foldLabel)

	// Fold row text must be left-aligned (near left edge of middle column, not centered).
	foldBox, ok := tt.Find(foldLabel)
	if !ok {
		t.Fatal("missing fold row")
	}
	// Sidebar is 206, middle padding 20, arrow ~20 -> left edge of title is well under 310 (center would be > 500).
	if foldBox.X > 320 {
		t.Errorf("fold row looks centered instead of left-aligned: box=%+v", foldBox)
	}

	// Clicking fold at the end of chat must hold its place (HoldPlace).
	beforeY := foldBox.Y
	mustClick(t, tt, foldLabel)
	waitText(t, tt, "读 a.go")
	afterBox, ok := tt.Find(foldLabel)
	if !ok || afterBox.Y != beforeY {
		t.Errorf("fold jumped on expand: Y=%v -> Y=%v (ok=%v)", beforeY, afterBox.Y, ok)
	}

	// Collapse back and scroll slightly so 展开全文 is visible, then click 展开全文 and verify HoldPlace.
	mustClick(t, tt, foldLabel)
	waitGone(t, tt, "读 a.go")
	expandBefore, ok := tt.Find("展开全文")
	if !ok {
		t.Fatal("missing 展开全文 button")
	}
	mustClick(t, tt, "展开全文")
	waitGone(t, tt, "展开全文")
	// The user bubble's top stays anchored; fold below moved down rather than pulling the bubble up.
	if r, ok := tt.Find("段落 24"); ok && r.Y > expandBefore.Y {
		t.Errorf("unexpected upward jump after expanding long text")
	}
}

func TestBubblesSettleAndDuplicateText(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "0", Role: "assistant", Text: "准备好了", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "准备好了")

	// Send the exact same sentence twice before the record reflects either.
	mustClick(t, tt, "消息草稿")
	tt.Type("重复一句")
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "first bubble", func() bool { return countSubstring(tt.Texts(), "重复一句") == 1 })

	mustClick(t, tt, "消息草稿")
	tt.Type("重复一句")
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "two bubbles", func() bool { return countSubstring(tt.Texts(), "重复一句") == 2 })
	waitCond(t, tt, "both sends settled", func() bool { return len(s.callsOf("send")) == 2 && !tt.HasText("发送中") })

	// Record gets the first occurrence: total still 2 (1 record + 1 bubble).
	s.push(func() {
		s.messages["lead"] = append(s.messages["lead"],
			harness.Message{ID: "u1", Role: "user", Text: "重复一句", At: 20},
			harness.Message{ID: "a1", Role: "assistant", Text: "收到第一条", At: 21},
		)
		s.live["lead"] = rpc.Live{Thread: "lead", State: "working", Size: 2}
	})
	waitText(t, tt, "收到第一条")
	if n := countSubstring(tt.Texts(), "重复一句"); n != 2 {
		t.Fatalf("after 1st record msg: count = %d, want 2; texts=%q", n, tt.Texts())
	}

	// Record gets the second occurrence: both bubbles settle, total still 2.
	s.push(func() {
		s.messages["lead"] = append(s.messages["lead"],
			harness.Message{ID: "u2", Role: "user", Text: "重复一句", At: 30},
			harness.Message{ID: "a2", Role: "assistant", Text: "收到第二条", At: 31},
		)
		s.live["lead"] = rpc.Live{Thread: "lead", State: "idle", Size: 3}
	})
	waitText(t, tt, "收到第二条")
	waitGone(t, tt, "发送中")
	if n := countSubstring(tt.Texts(), "重复一句"); n != 2 {
		t.Fatalf("after 2nd record msg: count = %d, want 2; texts=%q", n, tt.Texts())
	}

	// Also verify two identical bubbles arriving in ONE fetch both settle (regression check).
	mustClick(t, tt, "消息草稿")
	tt.Type("同时到达")
	tt.Key(0, ui.KeyEnter)
	mustClick(t, tt, "消息草稿")
	tt.Type("同时到达")
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "two simultaneous bubbles", func() bool { return countSubstring(tt.Texts(), "同时到达") == 2 })
	waitCond(t, tt, "batch sends settled", func() bool { return len(s.callsOf("send")) == 4 && !tt.HasText("发送中") })
	s.push(func() {
		s.messages["lead"] = append(s.messages["lead"],
			harness.Message{ID: "u3", Role: "user", Text: "同时到达", At: 40},
			harness.Message{ID: "u4", Role: "user", Text: "同时到达", At: 41},
			harness.Message{ID: "a3", Role: "assistant", Text: "收到两句", At: 42},
		)
		s.live["lead"] = rpc.Live{Thread: "lead", State: "idle", Size: 4}
	})
	waitText(t, tt, "收到两句")
	waitGone(t, tt, "发送中")
	if n := countSubstring(tt.Texts(), "同时到达"); n != 2 {
		t.Errorf("after batch settle: count = %d, want 2; texts=%q", n, tt.Texts())
	}
}

func TestUncertainDelivery(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "0", Role: "assistant", Text: "在线", At: 1}}

	var mu sync.Mutex
	mode := "uncertain"
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op != "send" {
			return rpc.Response{}, nil, false
		}
		mu.Lock()
		m := mode
		mu.Unlock()
		switch m {
		case "uncertain":
			return rpc.Response{Delivery: "uncertain"}, nil, true
		case "failed":
			return rpc.Response{Error: "message not sent"}, nil, true
		}
		return rpc.Response{}, nil, false
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "在线")

	mustClick(t, tt, "消息草稿")
	tt.Type("重要指令")
	tt.Key(0, ui.KeyEnter)
	waitText(t, tt, "未确认送达")

	// Advance 30s: must NEVER auto-resend.
	tt.Advance(30 * time.Second)
	if n := len(s.callsOf("send")); n != 1 {
		t.Fatalf("uncertain message auto-resent: %d send calls", n)
	}
	// Restore puts text back into draft and removes bubble.
	mustClick(t, tt, "放回输入框")
	waitGone(t, tt, "未确认送达")
	if !tt.HasExactText("重要指令") {
		t.Errorf("draft not restored: %q", tt.Texts())
	}

	// Failed send shows 没发出去 with 重新发送.
	mu.Lock()
	mode = "failed"
	mu.Unlock()
	mustClick(t, tt, "发送")
	waitText(t, tt, "没发出去")
	mu.Lock()
	mode = "ok"
	mu.Unlock()
	mustClick(t, tt, "重新发送")
	waitCond(t, tt, "resent", func() bool { return len(s.callsOf("send")) == 3 })
	waitGone(t, tt, "没发出去")

	// Server-held uncertain queued message shows resend & discard buttons.
	s.push(func() {
		s.live["lead"] = rpc.Live{
			Thread: "lead", State: "idle", Size: 1,
			Queue: []projects.Outgoing{{ID: "q9", Text: "排队未知", State: "uncertain"}},
		}
	})
	waitText(t, tt, "未确认送达，没有自动重发")
	mustClick(t, tt, "重新发送")
	waitCond(t, tt, "resend op", func() bool { return len(s.callsOf("resend")) == 1 })
	mustClick(t, tt, "不发了")
	waitCond(t, tt, "discard op", func() bool { return len(s.callsOf("discard")) == 1 })
}

func TestOfflineAndReconnect(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "断线前的记录", At: 10}}

	startAt := time.Date(2026, 5, 1, 10, 5, 0, 0, time.UTC)
	tt := openTestUI(t, s, 1360, 860, ui.TesterOptions{Now: startAt})
	waitText(t, tt, "断线前的记录")

	// Disconnect dev.
	s.setOffline(true)
	waitText(t, tt, "和 dev 断开了，正在重连。下面是 10:05 的内容。")
	// Existing content stays visible.
	if !tt.HasText("断线前的记录") || !tt.HasText("登录限流") {
		t.Fatalf("existing content lost while offline: %q", tt.Texts())
	}

	// User can write draft, cannot send.
	mustClick(t, tt, "消息草稿")
	tt.Type("断线草稿")
	if btn, ok := tt.AccessByRole(ui.RoleButton, "发送"); !ok || !btn.Disabled {
		t.Errorf("发送 should be disabled while offline: %+v", btn)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := s.callsOf("send"); len(got) != 0 {
		t.Fatalf("sent while offline: %+v", got)
	}

	// Reconnect and let watch retry timer (3s) run.
	s.setOffline(false)
	tt.Advance(4 * time.Second)
	waitGone(t, tt, "和 dev 断开了")

	// Draft is still there and now sends cleanly.
	if !tt.HasExactText("断线草稿") {
		t.Fatalf("draft lost on reconnect: %q", tt.Texts())
	}
	mustClick(t, tt, "发送")
	waitCond(t, tt, "sent after reconnect", func() bool { return len(s.callsOf("send")) == 1 })
	if got := s.callsOf("send")[0].Text; got != "断线草稿" {
		t.Errorf("sent %q, want 断线草稿", got)
	}
}

func TestFiveThousandMessages(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	msgs := make([]harness.Message, 5000)
	for i := range msgs {
		role := "assistant"
		if i%2 == 0 {
			role = "user"
		}
		msgs[i] = harness.Message{ID: fmt.Sprintf("m%d", i), Role: role, Text: fmt.Sprintf("大对话行-%04d", i), At: int64(i + 1)}
	}
	s.messages["lead"] = msgs

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "大对话行-4999")
	if tt.HasText("大对话行-0000") {
		t.Fatal("list should virtualize and not render row 0 when at row 4999")
	}

	box, ok := tt.Find("大对话行-4999")
	if !ok {
		t.Fatal("missing last row")
	}
	p := ui.Point{X: box.X + box.W/2, Y: box.Y - 120}
	tt.MoveTo(p)
	for range 20 {
		tt.Scroll(p, 0, -240)
	}
	waitText(t, tt, "回到最新")
	if tt.HasText("大对话行-4999") {
		t.Fatal("expected scrolling up to move away from row 4999")
	}
	mustClick(t, tt, "回到最新")
	waitText(t, tt, "大对话行-4999")
}

func TestSwitchLeadConnectsStretches(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "m1", Role: "user", Text: "第一段话", At: 20}}
	s.messages["lead2"] = []harness.Message{{ID: "m2", Role: "assistant", Text: "第二段话", At: 120}}
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op != "switchLead" {
			return rpc.Response{}, nil, false
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := &s.state.Projects[0]
		p.ProjectThreads = append(p.ProjectThreads, projects.Thread{ID: "lead2", Agent: "codex", Model: "gpt-5"})
		p.Leads = append(p.Leads, projects.Lead{Thread: "lead2", At: 100})
		p.PrimaryID = "lead2"
		s.live["lead2"] = rpc.Live{Thread: "lead2", State: "idle", Size: 1}
		s.version++
		s.cursor++
		return s.snapLocked(), nil, true
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "第一段话")

	mustClick(t, tt, "换 agent")
	waitText(t, tt, "换主对话的 agent")
	mustClick(t, tt, "切换")

	waitText(t, tt, "已换成 Codex · gpt-5")
	waitText(t, tt, "第二段话")
	if !tt.HasText("第一段话") {
		t.Fatalf("previous lead stretch disconnected: %q", tt.Texts())
	}

	// Opening fresh with earlier stretch unloaded shows "看之前和 Claude Code 的对话", clicking loads & connects.
	s2 := newFakeServer(t, s.cloneState(), s.cloneLive())
	s2.messages["lead"] = s.messages["lead"]
	s2.messages["lead2"] = s.messages["lead2"]
	tt2 := openTestUI(t, s2, 1360, 860)
	waitText(t, tt2, "看之前和 Claude Code 的对话")
	waitText(t, tt2, "第二段话")
	mustClick(t, tt2, "看之前和 Claude Code 的对话")
	waitText(t, tt2, "第一段话")
	waitGone(t, tt2, "看之前和 Claude Code 的对话")
}

func TestHoldAndResume(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "正在协调", At: 10}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "全部停止")

	mustClick(t, tt, "全部停止")
	waitText(t, tt, "已全部停止。线程的回报先留着，点继续才送给主对话。")
	waitCond(t, tt, "全部停止 button gone", func() bool { return !tt.HasExactText("全部停止") })
	if len(s.callsOf("hold")) != 1 {
		t.Fatalf("expected 1 hold call, got %d", len(s.callsOf("hold")))
	}

	mustClick(t, tt, "继续")
	waitGone(t, tt, "已全部停止")
	if len(s.callsOf("resume")) != 1 {
		t.Fatalf("expected 1 resume call, got %d", len(s.callsOf("resume")))
	}

	// Loop auto-hold notice.
	s.push(func() {
		s.state.Projects[0].Held = "loop"
		s.version++
	})
	waitText(t, tt, "连续 10 次都是线程回报在推动")
}

func TestSendNetworkErrorBecomesUncertain(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "在的", At: 1}}
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op == "send" {
			return rpc.Response{}, errors.New("连接断了"), true
		}
		return rpc.Response{}, nil, false
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "在的")
	mustClick(t, tt, "消息草稿")
	tt.Type("网络中断消息")
	tt.Key(0, ui.KeyEnter)
	waitText(t, tt, "未确认送达")
	mustClick(t, tt, "知道了")
	waitGone(t, tt, "未确认送达")
}
