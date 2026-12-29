package main

import (
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func tidyFixture(t *testing.T, now int64) *fakeServer {
	t.Helper()
	return newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1", Rev: 1,
				Memory:         "手写记忆第一条。",
				Digest:         "- 登录接口按账号每分钟最多 5 次\n- 首页间距统一用 4 的倍数",
				TidyAt:         now - 120_000,
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
				Tidies: []projects.Tidy{
					{
						ID: "td1", At: now - 300_000,
						Added: []string{"- 首页间距统一用 4 的倍数"}, Removed: []string{"- 旧草稿条目"},
						InputTokens: 800, OutputTokens: 120, CostUSD: 0.0012,
					},
					{
						ID: "td2", At: now - 120_000,
						Added: []string{"- 登录接口按账号每分钟最多 5 次"}, Removed: []string{"- 过期接口限制"},
						InputTokens: 1200, OutputTokens: 240, CostUSD: 0.0024,
					},
				},
			},
		},
	}, map[string]rpc.Live{
		"l1": {Thread: "l1", State: "idle", Size: 1},
	})
}

func TestMemoryTidyRequestsAndTimeline(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := tidyFixture(t, now)
	s.messages["l1"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "先看下记忆", At: now - 400_000},
		{ID: "m2", Role: "assistant", Text: "好的，已记住。", At: now - 50_000},
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "整理了项目记忆：加 1 行，去 1 行")

	// Timeline has two tidy rows, but only the latest (td2) has 撤回.
	if countSubstring(tt.Texts(), "整理了项目记忆：加 1 行，去 1 行") != 2 {
		t.Fatalf("expected 2 tidy timeline rows, got %q", tt.Texts())
	}
	if countSubstring(tt.Texts(), "撤回") != 1 {
		t.Fatalf("only latest non-undone tidy should show 撤回, got %q", tt.Texts())
	}

	// Clicking 看改动 in timeline opens project settings with diff expanded.
	mustClick(t, tt, "看改动")
	waitText(t, tt, "整理出的记忆")
	waitText(t, tt, "- 登录接口按账号每分钟最多 5 次")
	waitText(t, tt, "- 过期接口限制")
	if !tt.HasText("1200/240 tokens") || !tt.HasText("$0.0024") {
		t.Fatalf("missing token/cost summary in %q", tt.Texts())
	}

	// 1. dropDigest sends exact line including "- ".
	mustClick(t, tt, "删掉：- 首页间距统一用 4 的倍数")
	waitCond(t, tt, "dropDigest", func() bool { return len(s.callsOf("dropDigest")) == 1 })
	if got := s.callsOf("dropDigest")[0]; got.Project != "p1" || got.Text != "- 首页间距统一用 4 的倍数" {
		t.Fatalf("dropDigest = %+v", got)
	}
	tt.Frame()

	// 2. autoTidy toggles TidyOff.
	mustClick(t, tt, "自动整理")
	waitCond(t, tt, "autoTidy", func() bool { return len(s.callsOf("autoTidy")) == 1 })
	if got := s.callsOf("autoTidy")[0]; got.Project != "p1" || !got.TidyOff {
		t.Fatalf("autoTidy = %+v", got)
	}
	tt.Frame()

	// 3. tidy sends Op: "tidy".
	mustClick(t, tt, "现在整理")
	waitCond(t, tt, "tidy", func() bool { return len(s.callsOf("tidy")) == 1 })
	if got := s.callsOf("tidy")[0]; got.Project != "p1" {
		t.Fatalf("tidy = %+v", got)
	}
	tt.Frame()

	// Tidying state disables button and shows 正在整理….
	s.push(func() {
		s.version++
		s.state.Projects[0].Tidying = true
		s.state.Projects[0].TidyTrouble = "模型超时，稍后重试"
	})
	waitText(t, tt, "正在整理…")
	waitText(t, tt, "模型超时，稍后重试")

	// 4. undoTidy sends Item: "td2", updates to 已撤回.
	tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 200)
	mustClick(t, tt, "撤回这次整理")
	waitCond(t, tt, "undoTidy", func() bool { return len(s.callsOf("undoTidy")) == 1 })
	if got := s.callsOf("undoTidy")[0]; got.Project != "p1" || got.Item != "td2" {
		t.Fatalf("undoTidy = %+v", got)
	}
	waitText(t, tt, "已撤回")
}

func TestMemoryTidySettingsFormSyncRules(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := tidyFixture(t, now)
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "就绪", At: now}}
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "就绪")

	mustClick(t, tt, "项目更多")
	if err := tt.ChooseMenuItem("项目设置"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "整理出的记忆")

	// Clean form: background tidy updates Memory and Rev -> form refreshes automatically.
	s.push(func() {
		s.version++
		s.state.Projects[0].Rev = 2
		s.state.Projects[0].Memory = "整理后更新的手写记忆。"
	})
	waitText(t, tt, "整理后更新的手写记忆。")

	// Dirty form: user edits Memory, then dropDigest / background tidy runs -> user draft stays intact, save hits conflict.
	mustClick(t, tt, "项目记忆")
	tt.Type("用户未保存补充")
	mustClick(t, tt, "删掉：- 首页间距统一用 4 的倍数")
	waitCond(t, tt, "dropDigest", func() bool { return len(s.callsOf("dropDigest")) == 1 })
	tt.Frame()
	if !tt.HasText("用户未保存补充") {
		t.Fatalf("dirty form draft lost after dropDigest: %q", tt.Texts())
	}

	// Background tidy bumps Rev to 3 while form is dirty -> draft stays, save reports conflict.
	s.push(func() {
		s.version++
		s.state.Projects[0].Rev = 3
		s.state.Projects[0].Memory = "后台又改了一次。"
	})
	tt.Advance(100 * time.Millisecond)
	if !tt.HasText("用户未保存补充") {
		t.Fatalf("dirty form draft overwritten by background update: %q", tt.Texts())
	}
	mustClick(t, tt, "保存设置")
	waitText(t, tt, "这一项刚在别处改过，你的草稿还在")
}

func TestMemoryTidyScreenshots(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		now := time.Unix(1_000_000, 0).UnixMilli()
		s := tidyFixture(t, now)
		s.messages["l1"] = []harness.Message{
			{ID: "m1", Role: "user", Text: "给登录接口加限流并统一首页间距", At: now - 400_000},
			{ID: "m2", Role: "assistant", Text: "好的，已记录这两条约束。", At: now - 50_000},
		}
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "整理了项目记忆：加 1 行，去 1 行")
		saveShot(t, tt, "tidy-"+mode+"-1360-chat")

		mustClick(t, tt, "看改动")
		waitText(t, tt, "整理出的记忆")
		waitText(t, tt, "- 过期接口限制")
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 400)
		saveShot(t, tt, "tidy-"+mode+"-1360-settings")
	})
}
