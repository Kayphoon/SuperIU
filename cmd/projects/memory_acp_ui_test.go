package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAgyACPAgentNameAndIcon(t *testing.T) {
	if !slices.Contains(agents, "agy-acp") {
		t.Fatalf("agents %v missing agy-acp", agents)
	}
	if got := agentNames["agy-acp"]; got != "agy ACP" {
		t.Fatalf("agentNames[agy-acp] = %q, want %q", got, "agy ACP")
	}
	if got := agentSVG("agy-acp"); got != icoAgentAgy {
		t.Fatalf("agentSVG(agy-acp) = %v, want icoAgentAgy", got)
	}
	for _, colorMode := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			theme(ui.Current())
			hbox(s.Padding(sp12)).Children(func() {
				agentIconMode("agy-acp", 16, colorSoft, colorMode)
			})
		}, 200, 80, ui.TesterOptions{})
		tt.Advance(time.Second)
		if _, ok := tt.Find("ACP"); !ok {
			tt.Close()
			t.Fatalf("colorMode=%v: missing ACP badge for agy-acp", colorMode)
		}
		tt.Close()
	}
}

func TestMemoryEditNoteTimelineAndForget(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "lead",
			ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
			Notes: []projects.Note{
				{ID: "n1", Text: "旧版规范", At: now + 1},
				{ID: "n2", Old: "旧值", Text: "新值", At: now + 2},
			},
		}},
	}
	gotMarks := marks(st, st.Projects[0], 0, 0)
	if len(gotMarks) != 2 || gotMarks[1].old != "旧值" || gotMarks[1].text != "新值" {
		t.Fatalf("marks() = %+v, want second note old=旧值 text=新值", gotMarks)
	}

	s := newFakeServer(t, st, map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}})
	s.messages["lead"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "hi", At: now},
		{ID: "m2", Role: "assistant", Text: "ok", At: now + 5},
	}
	tt := openTestUI(t, s, 1100, 760)
	waitText(t, tt, "记住了：旧版规范")
	waitText(t, tt, "改了记忆：旧值 → 新值")
	if _, ok := tt.Find("·"); !ok {
		t.Fatal("missing middle dot separator on edited memory row")
	}
	mustClick(t, tt, "撤回")
	waitCond(t, tt, "forget call sent", func() bool { return len(s.callsOf("forget")) == 1 })
}

func TestProjectSettingsTidyChangesAbsorbed(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "lead",
			ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
			Tidies: []projects.Tidy{{
				ID:       "tidy1",
				At:       now,
				Model:    "claude-haiku",
				Added:    []string{"新增规则 A"},
				Removed:  []string{"过期规则 B"},
				Absorbed: []projects.Note{{ID: "n1", Text: "并入的记忆行 C", At: now}},
			}},
		}},
	}
	s := newFakeServer(t, st, map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}})
	tt := openTestUI(t, s, 1100, 820)
	waitText(t, tt, "项目甲")
	mustClick(t, tt, "项目更多")
	if err := tt.ChooseMenuItem("项目设置"); err != nil {
		t.Fatalf("ChooseMenuItem(项目设置): %v", err)
	}
	waitText(t, tt, "看改动")
	tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 400)
	mustClick(t, tt, "看改动")
	waitText(t, tt, "新增规则 A")
	waitText(t, tt, "过期规则 B")
	waitText(t, tt, "从项目记忆并进来的行")
	waitText(t, tt, "并入的记忆行 C")
}

func TestMemoryACPScreenshots(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		now := time.Unix(1_000_000, 0).UnixMilli()
		st := projects.State{
			Active: "p1",
			Projects: []projects.Project{{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "lead",
				Memory:         "- 手写规则：保持接口兼容\n- 改后规则：单测走 CI",
				Digest:         "- 统一使用中文报错信息\n- 不在特性分支改版本号",
				ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude", Model: "sonnet"}},
				Notes: []projects.Note{
					{ID: "n1", Text: "新增一条记忆", At: now + 1},
					{ID: "n2", Old: "旧规则", Text: "改后规则：单测走 CI", At: now + 2},
				},
				Tidies: []projects.Tidy{{
					ID:           "tidy1",
					At:           now + 3,
					Model:        "claude-haiku",
					Added:        []string{"- 统一使用中文报错信息"},
					Removed:      []string{"- 过期临时规则"},
					Absorbed:     []projects.Note{{ID: "n0", Text: "已并入的项目记忆行", At: now}},
					InputTokens:  1200,
					OutputTokens: 180,
					CostUSD:      0.0018,
				}},
			}},
		}
		s := newFakeServer(t, st, map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}})
		s.messages["lead"] = []harness.Message{
			{ID: "m1", Role: "user", Text: "请把单测规范记进记忆", At: now},
			{ID: "m2", Role: "assistant", Text: "已通过 MCP 更新项目记忆。", At: now + 5},
		}
		tt := openTestUI(t, s, 1280, 840, opt)
		waitText(t, tt, "改了记忆：旧规则 → 改后规则：单测走 CI")
		waitText(t, tt, "整理了项目记忆：加 1 行，去 1 行")
		saveShot(t, tt, "mcp-acp-"+mode+"-chat")

		mustClick(t, tt, "Claude Code · sonnet")
		waitText(t, tt, "agy ACP")
		saveShot(t, tt, "mcp-acp-"+mode+"-agent-menu")
		tt.Key(0, ui.KeyEscape)

		mustClick(t, tt, "项目更多")
		if err := tt.ChooseMenuItem("项目设置"); err != nil {
			t.Fatalf("ChooseMenuItem(项目设置): %v", err)
		}
		waitText(t, tt, "看改动")
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 400)
		mustClick(t, tt, "看改动")
		waitText(t, tt, "从项目记忆并进来的行")
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, 200)
		saveShot(t, tt, "mcp-acp-"+mode+"-settings-diff")
	})
}

func TestAgyACPHidesTerminalEntries(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "lead",
			ProjectThreads: []projects.Thread{{ID: "lead", Agent: "agy-acp"}},
			Features: []projects.Feature{{
				ID: "f1", Title: "ACP 任务", Status: "doing", UpdatedAt: now,
				Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "agy-acp", Parent: "lead", CreatedAt: now}},
			}},
		}},
	}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "needs_you", Size: 1},
		"t1":   {Thread: "t1", State: "error", Size: 1},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "ACP 回复", At: now}}
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op == "messages" && q.Thread == "t1" {
			return rpc.Response{Error: "no unambiguous current session record"}, nil, true
		}
		return rpc.Response{}, nil, false
	}
	tt := openTestUI(t, s, 1280, 820)
	waitText(t, tt, "ACP 回复")
	if _, ok := tt.Find("查看终端"); ok {
		t.Fatal("titleBar should hide terminal switch for agy-acp")
	}
	if _, ok := tt.Find("打开终端"); ok {
		t.Fatal("askCard should hide 打开终端 for agy-acp")
	}

	mustClick(t, tt, "ACP 任务")
	waitText(t, tt, "它出错停下了")
	if _, ok := tt.Find("看终端"); ok {
		t.Fatal("stopCard should hide 看终端 for agy-acp")
	}
	if _, ok := tt.Find("查看终端"); ok {
		t.Fatal("paneBar should hide terminal switch for agy-acp")
	}
	if _, ok := tt.Find("还不能确认是哪条会话，先显示 dev 上的终端。"); ok {
		t.Fatal("conversation should not auto-switch to rawScreen for agy-acp")
	}
}
