package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestSameTextAndCountText(t *testing.T) {
	sameCases := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", "hello world", "hello world", true},
		{"extra spaces and newlines", "  hello \n\t world  ", "hello world", true},
		{"chinese", "加上 登录限流", "加上\n登录限流", true},
		{"different", "hello world", "hello there", false},
		{"empty vs spaces", "", "   \t\n ", true},
	}
	for _, tc := range sameCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameText(tc.a, tc.b); got != tc.want {
				t.Errorf("sameText(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}

	msgs := []harness.Message{
		{ID: "1", Role: "user", Text: "你好 世界"},
		{ID: "2", Role: "assistant", Text: "你好 世界"},
		{ID: "3", Role: "user", Kind: "brief", Text: "你好 世界"},
		{ID: "4", Role: "user", Text: "你好\n世界"},
		{ID: "5", Role: "user", Text: "别的话"},
	}
	if got := countText(msgs, "  你好   世界 "); got != 2 {
		t.Errorf("countText = %d, want 2", got)
	}
	if got := countText(msgs, "不存在"); got != 0 {
		t.Errorf("countText(missing) = %d, want 0", got)
	}
}

func TestSettle(t *testing.T) {
	msg := func(id, text string) harness.Message { return harness.Message{ID: id, Role: "user", Text: text} }
	cases := []struct {
		name    string
		bubbles []bubble
		msgs    []harness.Message
		wantIDs []string
	}{
		{
			name:    "single settles when record shows it",
			bubbles: []bubble{{id: "b1", text: "你好", state: "sent", had: 0}},
			msgs:    []harness.Message{msg("1", "你好")},
			wantIDs: nil,
		},
		{
			name:    "single stays while record only has older copy",
			bubbles: []bubble{{id: "b1", text: "你好", state: "sent", had: 1}},
			msgs:    []harness.Message{msg("1", "你好")},
			wantIDs: []string{"b1"},
		},
		{
			name: "two identical bubbles settle one by one",
			bubbles: []bubble{
				{id: "b1", text: "检查", state: "sent", had: 0},
				{id: "b2", text: "检查", state: "sent", had: 1},
			},
			msgs:    []harness.Message{msg("1", "检查")},
			wantIDs: []string{"b2"},
		},
		{
			name: "two identical bubbles both settle together",
			bubbles: []bubble{
				{id: "b1", text: "检查", state: "sent", had: 0},
				{id: "b2", text: "检查", state: "sent", had: 1},
			},
			msgs:    []harness.Message{msg("1", "检查"), msg("2", "检查")},
			wantIDs: nil,
		},
		{
			name: "two identical bubbles with had zero wait for two messages",
			bubbles: []bubble{
				{id: "b1", text: "检查", state: "sent", had: 0},
				{id: "b2", text: "检查", state: "sent", had: 0},
			},
			msgs:    []harness.Message{msg("1", "检查")},
			wantIDs: []string{"b2"},
		},
		{
			name: "failed bubble never settles even when same text exists",
			bubbles: []bubble{
				{id: "b1", text: "检查", state: "failed", had: 0},
				{id: "b2", text: "检查", state: "sent", had: 0},
			},
			msgs:    []harness.Message{msg("1", "检查")},
			wantIDs: []string{"b1"},
		},
		{
			name:    "whitespace differences still settle",
			bubbles: []bubble{{id: "b1", text: "a  b\nc", state: "sending", had: 0}},
			msgs:    []harness.Message{msg("1", "a b c")},
			wantIDs: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := settle(tc.bubbles, tc.msgs)
			var ids []string
			for _, b := range got {
				ids = append(ids, b.id)
			}
			if !slices.Equal(ids, tc.wantIDs) {
				t.Errorf("settle kept %v, want %v", ids, tc.wantIDs)
			}
		})
	}
}

func TestFoldTitle(t *testing.T) {
	cases := []struct {
		name  string
		calls []harness.Message
		want  string
	}{
		{
			name: "read and run combined",
			calls: []harness.Message{
				{Role: "tool", Kind: "read"}, {Role: "tool", Kind: "read"},
				{Role: "tool", Kind: "read"}, {Role: "tool", Kind: "read"},
				{Role: "tool", Kind: "run"}, {Role: "tool", Kind: "run"},
			},
			want: "读了 4 个文件，跑了 2 条命令",
		},
		{
			name: "all tool kinds in canonical order",
			calls: []harness.Message{
				{Role: "tool", Kind: ""}, {Role: "tool", Kind: "ask"},
				{Role: "tool", Kind: "todo"}, {Role: "tool", Kind: "agent"},
				{Role: "tool", Kind: "web"}, {Role: "tool", Kind: "run"},
				{Role: "tool", Kind: "edit"}, {Role: "tool", Kind: "search"},
				{Role: "tool", Kind: "read"},
			},
			want: "读了 1 个文件，搜了 1 次，改了 1 处，跑了 1 条命令，看了 1 个网页，派了 1 个子代理，更新了 1 次步骤，提了 1 个问题，用了 1 次其他工具",
		},
		{
			name:  "thinking only",
			calls: []harness.Message{{Role: "thinking", Text: "思考"}},
			want:  "想了想",
		},
		{
			name: "tool with failed result",
			calls: []harness.Message{
				{Role: "tool", Kind: "run"},
				{Role: "tool", Kind: "result", Failed: true},
				{Role: "tool", Kind: "result", Failed: false},
			},
			want: "跑了 1 条命令，1 次没成功",
		},
		{
			name:  "only failed result has no leading comma",
			calls: []harness.Message{{Role: "tool", Kind: "result", Failed: true}},
			want:  "1 次没成功",
		},
		{
			name:  "only non-failed result",
			calls: []harness.Message{{Role: "tool", Kind: "result", Text: "ok"}},
			want:  "工具输出",
		},
		{
			name:  "empty",
			calls: nil,
			want:  "工具输出",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := foldTitle(tc.calls); got != tc.want {
				t.Errorf("foldTitle = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMessageRows(t *testing.T) {
	msgs := []harness.Message{
		{ID: "1", Role: "user", Kind: "brief", Text: "项目指令", At: 10},
		{ID: "2", Role: "user", Text: "帮我修登录", At: 20},
		{ID: "3", Role: "thinking", Text: "先看代码", At: 30},
		{ID: "4", Role: "tool", Kind: "read", Title: "读 a.go", At: 35},
		{ID: "5", Role: "tool", Kind: "run", Title: "go test", At: 50},
		{ID: "6", Role: "assistant", Text: "修好了", At: 70},
		{ID: "7", Role: "user", Kind: "report", Title: "登录限流", Text: "通过", At: 90},
	}
	ms := []row{
		{key: "task:f1", kind: "task", item: "f1", at: 40},
		{key: "note:n1", kind: "note", item: "n1", text: "记住了", at: 100},
	}
	got := messageRows("t1", msgs, ms)
	type wantRow struct{ key, kind, title string }
	want := []wantRow{
		{"1", "brief", ""},
		{"2", "user", ""},
		{"run:3", "tools", "读了 1 个文件"},
		{"task:f1", "task", ""},
		{"run:5", "tools", "跑了 1 条命令"},
		{"6", "assistant", ""},
		{"7", "report", "登录限流"},
		{"note:n1", "note", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i].key != want[i].key || got[i].kind != want[i].kind || got[i].title != want[i].title {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestBetween(t *testing.T) {
	msgs := []harness.Message{
		{ID: "0", At: 0},
		{ID: "1", At: 50},
		{ID: "2", At: 0}, // inherits 50
		{ID: "3", At: 150},
		{ID: "4", At: 0}, // inherits 150
		{ID: "5", At: 250},
	}
	cases := []struct {
		name     string
		from, to int64
		wantIDs  []string
	}{
		{"all", 0, 0, []string{"0", "1", "2", "3", "4", "5"}},
		{"first stretch", 0, 100, []string{"0", "1", "2"}},
		{"middle stretch excludes leading zero-time", 100, 200, []string{"3", "4"}},
		{"last stretch excludes leading zero-time", 200, 0, []string{"5"}},
		{"empty range", 300, 400, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := between(msgs, tc.from, tc.to)
			var ids []string
			for _, m := range got {
				ids = append(ids, m.ID)
			}
			if !slices.Equal(ids, tc.wantIDs) {
				t.Errorf("between(%d, %d) = %v, want %v", tc.from, tc.to, ids, tc.wantIDs)
			}
		})
	}

	t.Run("timeless record shows in last stretch", func(t *testing.T) {
		timeless := []harness.Message{{ID: "a"}, {ID: "b"}}
		if got := between(timeless, 200, 0); len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
			t.Errorf("between(timeless, 200, 0) = %+v, want [a b]", got)
		}
		if got := between(timeless, 0, 100); len(got) != 0 {
			t.Errorf("between(timeless, 0, 100) = %+v, want nil", got)
		}
	})
}

func TestMarks(t *testing.T) {
	p := projects.Project{
		Features: []projects.Feature{
			{ID: "f1", Threads: []projects.Thread{{ID: "t1", Parent: "lead", CreatedAt: 50}}},
			{ID: "f2", Threads: []projects.Thread{{ID: "t2", Parent: "", CreatedAt: 40}}}, // manual, not dispatched
			{ID: "f3", Threads: []projects.Thread{{ID: "t3", Parent: "lead", CreatedAt: 150}}},
		},
		Notes: []projects.Note{
			{ID: "n1", Text: "原则一", At: 30},
			{ID: "n2", Text: "原则二", At: 120},
		},
	}
	got := marks(projects.State{}, p, 20, 140)
	var keys []string
	for _, r := range got {
		keys = append(keys, r.key)
	}
	want := []string{"note:n1", "task:f1", "note:n2"}
	if !slices.Equal(keys, want) {
		t.Errorf("marks = %v, want %v", keys, want)
	}
}

func TestWaitingRows(t *testing.T) {
	queue := []projects.Outgoing{
		{ID: "q1", Text: "等启动发", State: "queued"},
		{ID: "r1", Text: "raw report body", State: "queued"},
		{ID: "q2", Text: "未知结果", State: "uncertain"},
	}
	reports := []projects.Report{{ID: "r1"}}
	bubbles := []bubble{
		{id: "b1", text: "等启动发", state: "waiting"}, // deduped by queue
		{id: "b2", text: "刚发出的", state: "sending"},
		{id: "b3", text: "没发出去", state: "failed"},
	}
	got := waitingRows(projects.Project{Reports: reports}, "t1", bubbles, queue)
	type wantRow struct{ key, kind, text, title string }
	want := []wantRow{
		{"queue:q1", "waiting", "等启动发", "queued"},
		{"queue:r1", "waiting", "线程回报", "queued"},
		{"queue:q2", "waiting", "未知结果", "uncertain"},
		{"bubble:b2", "pending", "刚发出的", "sending"},
		{"bubble:b3", "pending", "没发出去", "failed"},
	}
	if len(got) != len(want) {
		t.Fatalf("waitingRows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].key != want[i].key || got[i].kind != want[i].kind || got[i].text != want[i].text || got[i].title != want[i].title {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestMainRows(t *testing.T) {
	p := projects.Project{
		PrimaryID: "l1",
		ProjectThreads: []projects.Thread{
			{ID: "l1", Agent: "claude"},
			{ID: "l2", Agent: "codex", Model: "gpt-5"},
		},
		Leads: []projects.Lead{
			{Thread: "l1", At: 10},
			{Thread: "l2", At: 100},
			{Thread: "l1", At: 200},
		},
	}
	store := map[string][]harness.Message{
		"l1": {{ID: "a1", Role: "user", Text: "第一段", At: 20}, {ID: "a2", Role: "user", Text: "第三段", At: 220}},
		"l2": {{ID: "b1", Role: "user", Text: "第二段", At: 120}},
	}
	t.Run("earlier unloaded shows button", func(t *testing.T) {
		rows := mainRows(projects.State{}, p, func(id string) ([]harness.Message, bool) {
			if id == "l1" {
				return store[id], true
			}
			return nil, false
		})
		if len(rows) < 2 || rows[0].kind != "earlier" || rows[0].item != "l2" || rows[1].kind != "divider" {
			t.Fatalf("rows = %+v", rows)
		}
		if rows[2].text != "第三段" || rows[2].key != "200:a2" {
			t.Errorf("stretch 3 row = %+v", rows[2])
		}
	})
	t.Run("all loaded connects stretches with dividers and unique keys", func(t *testing.T) {
		rows := mainRows(projects.State{}, p, func(id string) ([]harness.Message, bool) { return store[id], true })
		var kinds, texts, keys []string
		for _, r := range rows {
			kinds = append(kinds, r.kind)
			texts = append(texts, r.text+r.title)
			keys = append(keys, r.key)
		}
		if !slices.Equal(kinds, []string{"user", "divider", "user", "divider", "user"}) {
			t.Fatalf("kinds = %v", kinds)
		}
		if !slices.Equal(texts, []string{"第一段", "Codex · gpt-5接手", "第二段", "Claude Code接手", "第三段"}) {
			t.Fatalf("texts = %v", texts)
		}
		if !slices.Equal(keys, []string{"a1", "lead:100", "b1", "lead:200", "200:a2"}) {
			t.Fatalf("keys = %v", keys)
		}
	})
	t.Run("empty Leads falls back to PrimaryID", func(t *testing.T) {
		simple := projects.Project{PrimaryID: "l1", ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}}}
		rows := mainRows(projects.State{}, simple, func(id string) ([]harness.Message, bool) {
			return []harness.Message{{ID: "m1", Role: "user", Text: "hi", At: 1}}, true
		})
		if len(rows) != 1 || rows[0].text != "hi" {
			t.Fatalf("rows = %+v", rows)
		}
	})
	t.Run("timeless records still show after switching leads", func(t *testing.T) {
		noTime := map[string][]harness.Message{
			"l1": {{ID: "a1", Role: "user", Text: "无时间一"}, {ID: "a2", Role: "assistant", Text: "无时间二"}},
			"l2": {{ID: "b1", Role: "user", Text: "另一段"}},
		}
		// Only current resumed lead loaded: must still show its messages.
		rows := mainRows(projects.State{}, p, func(id string) ([]harness.Message, bool) {
			if id == "l1" {
				return noTime[id], true
			}
			return nil, false
		})
		var texts []string
		for _, r := range rows {
			if r.kind == "user" || r.kind == "assistant" {
				texts = append(texts, r.text)
			}
		}
		if !slices.Equal(texts, []string{"无时间一", "无时间二"}) {
			t.Fatalf("resumed timeless lead texts = %v, want [无时间一 无时间二]", texts)
		}
		// All stretches loaded: each timeless record appears once, not duplicated.
		all := mainRows(projects.State{}, p, func(id string) ([]harness.Message, bool) { return noTime[id], true })
		texts = nil
		for _, r := range all {
			if r.kind == "user" || r.kind == "assistant" {
				texts = append(texts, r.text)
			}
		}
		if !slices.Equal(texts, []string{"另一段", "无时间一", "无时间二"}) {
			t.Fatalf("all timeless stretches texts = %v, want [另一段 无时间一 无时间二]", texts)
		}
	})
}

func TestEngineTextAndHelpers(t *testing.T) {
	if got := engineText(projects.Thread{Agent: "codex", Model: "gpt-5", Effort: "high"}); got != "Codex · gpt-5 · high" {
		t.Errorf("engineText = %q", got)
	}
	if got := engineText(projects.Thread{Agent: "claude"}); got != "Claude Code" {
		t.Errorf("engineText = %q", got)
	}
	if got := pageStateText(rpc.Live{State: "needs_you", Ask: &harness.Ask{Question: "选哪个？"}}); got != "需要你" {
		t.Errorf("pageStateText(needs_you) = %q, want 需要你", got)
	}
	if got := stateText(rpc.Live{State: "needs_you", Ask: &harness.Ask{Question: "选哪个？"}}); got != "需要你 · 选哪个？" {
		t.Errorf("stateText(needs_you) = %q", got)
	}
	now := time.Unix(1_000_000, 0)
	if got := ago(now, now.Add(-30*time.Second).UnixMilli()); got != "刚刚" {
		t.Errorf("ago(30s) = %q", got)
	}
	if got := ago(now, now.Add(-5*time.Minute).UnixMilli()); got != "5 分钟前" {
		t.Errorf("ago(5m) = %q", got)
	}
	if got := ago(now, now.Add(-2*time.Hour).UnixMilli()); got != "2 小时前" {
		t.Errorf("ago(2h) = %q", got)
	}
	if got := ago(now, now.Add(-48*time.Hour).UnixMilli()); got != "2 天前" {
		t.Errorf("ago(48h) = %q", got)
	}
	if got := outputName(rpc.Output{Kind: "link", Path: "https://github.com/a/b/pull/42"}); got != "PR #42" {
		t.Errorf("outputName(link) = %q", got)
	}
	if got := firstLine("\n## 标题行\n正文"); got != "标题行" {
		t.Errorf("firstLine = %q", got)
	}
}

func TestWithTimeLabels(t *testing.T) {
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	ms := func(d time.Duration) int64 { return base.Add(d).UnixMilli() }

	t.Run("inserts label at 15 minutes and skips shorter gaps", func(t *testing.T) {
		rows := []row{
			{key: "1", kind: "user", text: "第一条", at: ms(0)},
			{key: "2", kind: "assistant", text: "14分59秒后", at: ms(15*time.Minute - time.Second)},
			{key: "3", kind: "user", text: "正好15分钟后", at: ms(30*time.Minute - time.Second)},
			{key: "4", kind: "assistant", text: "跨天消息", at: ms(26 * time.Hour)},
		}
		got := withTimeLabelsIn(rows, time.UTC)
		var kinds, texts []string
		for _, r := range got {
			kinds = append(kinds, r.kind)
			texts = append(texts, r.text)
		}
		wantKinds := []string{"user", "assistant", "time", "user", "time", "assistant"}
		if !slices.Equal(kinds, wantKinds) {
			t.Fatalf("kinds = %v, want %v", kinds, wantKinds)
		}
		if texts[2] != "10:29" || texts[4] != "05-02 12:00" {
			t.Errorf("time labels = [%q, %q], want [10:29, 05-02 12:00]", texts[2], texts[4])
		}
	})

	t.Run("timeless rows get no time label", func(t *testing.T) {
		rows := []row{
			{key: "1", kind: "user", text: "无时间一"},
			{key: "2", kind: "assistant", text: "无时间二"},
		}
		got := withTimeLabelsIn(rows, time.UTC)
		if len(got) != 2 {
			t.Fatalf("timeless rows got %d entries: %+v", len(got), got)
		}
	})
}

func TestMarksBatchGrouping(t *testing.T) {
	p := projects.Project{
		Features: []projects.Feature{
			{ID: "fLegacy1", Title: "旧记录甲", Threads: []projects.Thread{
				{ID: "tl1", N: 1, Agent: "pi", Parent: "lead1", Batch: "", CreatedAt: 10},
				{ID: "tl1b", N: 2, Agent: "codex", Parent: "lead1", Batch: "", CreatedAt: 12},
			}},
			{ID: "fLegacy2", Title: "旧记录乙", Threads: []projects.Thread{{ID: "tl2", N: 3, Agent: "pi", Parent: "lead1", Batch: "", CreatedAt: 15}}},
			{ID: "fB1a", Title: "批次甲一", Threads: []projects.Thread{
				{ID: "tb1", N: 4, Agent: "codex", Parent: "lead1", Batch: "turn-1", CreatedAt: 30},
				// Second thread on the SAME feature in the SAME batch (Pi + Codex).
				{ID: "tb1pi", N: 5, Agent: "pi", Parent: "lead1", Batch: "turn-1", CreatedAt: 32},
				// Third thread on the SAME feature in a DIFFERENT batch: must NOT mix into turn-1.
				{ID: "tb1later", N: 8, Agent: "agy", Parent: "lead1", Batch: "turn-2", CreatedAt: 58},
			}},
			{ID: "fB1b", Title: "批次甲二", Threads: []projects.Thread{{ID: "tb2", N: 6, Agent: "claude", Parent: "lead1", Batch: "turn-1", CreatedAt: 25}}},
			{ID: "fOtherParent", Title: "另一主对话同批次名", Threads: []projects.Thread{{ID: "to1", N: 7, Agent: "pi", Parent: "lead2", Batch: "turn-1", CreatedAt: 35}}},
			{ID: "fB2", Title: "批次乙", Threads: []projects.Thread{{ID: "tb4", N: 9, Agent: "codex", Parent: "lead1", Batch: "turn-2", CreatedAt: 60}}},
			{ID: "fManual", Title: "手动任务", Threads: []projects.Thread{{ID: "tm1", N: 10, Agent: "pi", Parent: "", Batch: "turn-1", CreatedAt: 20}}},
		},
	}
	got := marks(projects.State{}, p, 0, 0)
	type wantRow struct {
		key   string
		batch string
		items []string
		at    int64
	}
	want := []wantRow{
		{key: "task:fLegacy1", batch: "", items: []string{"tl1"}, at: 10},
		{key: "task:fLegacy1:tl1b", batch: "", items: []string{"tl1b"}, at: 12},
		{key: "task:fLegacy2", batch: "", items: []string{"tl2"}, at: 15},
		{key: "batch:lead1:turn-1", batch: "turn-1", items: []string{"tb2", "tb1", "tb1pi"}, at: 32},
		{key: "batch:lead2:turn-1", batch: "turn-1", items: []string{"to1"}, at: 35},
		{key: "batch:lead1:turn-2", batch: "turn-2", items: []string{"tb1later", "tb4"}, at: 60},
	}
	if len(got) != len(want) {
		t.Fatalf("marks = %+v, want %d rows", got, len(want))
	}
	for i, w := range want {
		if got[i].key != w.key || got[i].batch != w.batch || !slices.Equal(got[i].items, w.items) || got[i].at != w.at {
			t.Errorf("row %d = {key:%q batch:%q items:%v at:%d}, want %+v", i, got[i].key, got[i].batch, got[i].items, got[i].at, w)
		}
	}

	// Verify dispatchThreads isolates each batch without cross-batch mixing.
	turn1 := dispatchThreads(p, got[3])
	if len(turn1) != 3 || turn1[0].thread.ID != "tb2" || turn1[1].thread.ID != "tb1" || turn1[2].thread.ID != "tb1pi" {
		t.Fatalf("turn-1 threads = %+v", turn1)
	}
	turn2 := dispatchThreads(p, got[5])
	if len(turn2) != 2 || turn2[0].thread.ID != "tb1later" || turn2[1].thread.ID != "tb4" {
		t.Fatalf("turn-2 threads = %+v", turn2)
	}
	legacyA := dispatchThreads(p, got[0])
	legacyB := dispatchThreads(p, got[1])
	if len(legacyA) != 1 || legacyA[0].thread.ID != "tl1" || len(legacyB) != 1 || legacyB[0].thread.ID != "tl1b" {
		t.Fatalf("legacy empty-batch threads = %+v / %+v", legacyA, legacyB)
	}

	// Verify dispatchRowSummary for 1, 2 (distinct vs same feature), and 3+ threads.
	if c, titles := dispatchRowSummary(legacyA); c != "1 条线程" || titles != "旧记录甲" {
		t.Errorf("1-thread summary = (%q, %q)", c, titles)
	}
	if c, titles := dispatchRowSummary(turn2); c != "2 条线程" || titles != "批次甲一、批次乙" {
		t.Errorf("2-feature summary = (%q, %q)", c, titles)
	}
	if c, titles := dispatchRowSummary(turn1[1:3]); c != "2 条线程" || titles != "批次甲一" {
		t.Errorf("same-feature 2-thread summary = (%q, %q)", c, titles)
	}
	if c, titles := dispatchRowSummary(turn1); c != "3 条线程" || titles != "批次甲二" {
		t.Errorf("3-thread summary = (%q, %q)", c, titles)
	}
}

func TestWorkingThreadsFiltering(t *testing.T) {
	p := projects.Project{
		ID:        "p",
		PrimaryID: "lead",
		Features: []projects.Feature{
			{ID: "f1", Title: "进行中甲", Status: "doing", Threads: []projects.Thread{
				{ID: "t1a", N: 1, Agent: "codex", CreatedAt: 20},
				{ID: "t1b", N: 2, Agent: "pi", CreatedAt: 22},
			}},
			{ID: "f2", Title: "需要你乙", Status: "doing", Threads: []projects.Thread{{ID: "t2", N: 3, CreatedAt: 10}}},
			{ID: "f3", Title: "已归档丙", Status: "doing", Archived: true, Threads: []projects.Thread{{ID: "t3", N: 4, CreatedAt: 5}}},
			{ID: "f4", Title: "进行中丁", Status: "doing", Threads: []projects.Thread{{ID: "t4", N: 5, CreatedAt: 15}}},
			{ID: "f5", Title: "已完成戊", Status: "done", Threads: []projects.Thread{{ID: "t5", N: 6, CreatedAt: 25}}},
			{ID: "fLead", Title: "主对话自身", Status: "doing", Threads: []projects.Thread{{ID: "lead", N: 0, CreatedAt: 1}}},
		},
	}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "working", Step: "协调"},
		"t1a":  {Thread: "t1a", State: "working", Step: "写单测", Todos: []harness.Todo{{Text: "a", State: "done"}, {Text: "b", State: "working"}}},
		"t1b":  {Thread: "t1b", State: "working", Step: "跑集成", Todos: []harness.Todo{{Text: "x", State: "working"}}},
		"t2":   {Thread: "t2", State: "needs_you", Step: "等你"},
		"t3":   {Thread: "t3", State: "working", Step: "已归档不应出现"},
		"t4":   {Thread: "t4", State: "working", Step: "改样式"},
		"t5":   {Thread: "t5", State: "done"},
	}
	got := workingThreads(p, live)
	if len(got) != 3 || got[0].threadID != "t4" || got[1].threadID != "t1a" || got[2].threadID != "t1b" {
		t.Fatalf("workingThreads = %+v, want [t4 t1a t1b]", got)
	}
	if !got[1].multi || !got[2].multi || got[0].multi {
		t.Errorf("multi flags unexpected: %+v", got)
	}
	if got[1].doneTodos != 1 || got[1].totalTodos != 2 || got[2].doneTodos != 0 || got[2].totalTodos != 1 {
		t.Errorf("todo counts mismatch: t1a=%d/%d t1b=%d/%d", got[1].doneTodos, got[1].totalTodos, got[2].doneTodos, got[2].totalTodos)
	}
	home := p
	home.Home = true
	if got := workingThreads(home, live); len(got) != 0 {
		t.Errorf("home project should have no working subthreads, got %+v", got)
	}
}
