package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

// inboxFixture has things to decide in three projects, and one put away.
func inboxFixture(t *testing.T) *fakeServer {
	t.Helper()
	s := multiWindowFixture(t)
	now := time.Unix(1_000_000, 0)
	at := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	thread := func(id string) []projects.Thread { return []projects.Thread{{ID: id, N: 1, Agent: "codex"}} }
	s.state.Projects[0].Features = append(s.state.Projects[0].Features,
		projects.Feature{ID: "f3", Title: "整理发布说明", Status: "todo", UpdatedAt: at(5 * time.Hour)},
		projects.Feature{ID: "f4", Title: "升级依赖", Status: "done", UpdatedAt: at(48 * time.Hour), Threads: thread("t4")},
	)
	s.state.Projects = append(s.state.Projects,
		projects.Project{ID: "q", Name: "官网", Root: "/site", PrimaryID: "lead2", ProjectThreads: []projects.Thread{{ID: "lead2", Agent: "claude"}}, Features: []projects.Feature{
			{ID: "g1", Title: "修复图片加载", Status: "doing", UpdatedAt: at(20 * time.Minute), Threads: thread("u1")},
			{ID: "g2", Title: "补英文页面", Status: "doing", UpdatedAt: at(3 * time.Minute), Threads: thread("u2")},
			{ID: "g3", Title: "收起来的问题", Status: "doing", Archived: true, UpdatedAt: at(time.Minute), Threads: thread("u3")},
		}},
		projects.Project{ID: "r", Name: "数据同步", Root: "/sync", PrimaryID: "lead3", ProjectThreads: []projects.Thread{{ID: "lead3", Agent: "pi"}}},
		projects.Project{ID: "z", Name: "旧项目", Root: "/old", Archived: true, Features: []projects.Feature{{ID: "h1", Title: "不该出现", Status: "review", UpdatedAt: at(0), Threads: thread("v1")}}},
	)
	ask := func(id, question string) *harness.Ask {
		return &harness.Ask{ID: id, Question: question, Options: []harness.Option{{Label: "好"}, {Label: "不用"}}}
	}
	s.live["t4"] = rpc.Live{Thread: "t4", State: "idle"}
	s.live["u1"] = rpc.Live{Thread: "u1", State: "error", Reply: "模型服务返回 529，重试三次后停下。"}
	s.live["u2"] = rpc.Live{Thread: "u2", State: "working", Step: "翻译首页"}
	s.live["u3"] = rpc.Live{Thread: "u3", State: "needs_you", Ask: ask("x", "归档的不该问")}
	s.live["lead2"] = rpc.Live{Thread: "lead2", State: "idle"}
	s.live["lead3"] = rpc.Live{Thread: "lead3", State: "needs_you", Since: at(2 * time.Minute), Ask: ask("y", "先同步订单还是先同步库存？")}
	s.messages["lead2"] = []harness.Message{{ID: "l2", Role: "assistant", Text: "官网的主对话", At: 10}}
	s.messages["lead3"] = []harness.Message{{ID: "l3", Role: "assistant", Text: "同步的主对话", At: 10}}
	return s
}

func TestInboxItems(t *testing.T) {
	s := inboxFixture(t)
	now := time.Unix(1_000_000, 0)
	var got []string
	for _, i := range inboxItems(s.state, s.live, now, func(g string) bool { return g == "done" }) {
		if i.head {
			got = append(got, "# "+i.title)
			continue
		}
		got = append(got, strings.TrimSuffix(i.mark+" "+i.name+"/"+i.title+" "+i.line, " "))
	}
	want := []string{
		"# 等你批阅",
		"needs 商店/登录限流 旧入口要保留吗？",
		"needs 数据同步/主对话 先同步订单还是先同步库存？",
		"error 官网/修复图片加载 出错停了 · 模型服务返回 529，重试三次后停下。",
		"review 商店/首页改版 待验收 · 标题改大了。",
		"# 进行中",
		"doing 官网/补英文页面",
		"# 待开始",
		"todo 商店/整理发布说明",
		"# 已完成",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	s.state.Projects[1].Held = "loop"
	items := inboxItems(s.state, s.live, now, nil)
	if i := slices.IndexFunc(items, func(i inboxItem) bool { return i.id == "chat:lead2" }); i < 0 || items[i].mark != "needs" || !strings.Contains(items[i].line, "等你说一句") {
		t.Errorf("a paused main chat is missing: %+v", items)
	}
}

// The page lists what waits in every project. Its tasks open beside it, and
// going on to the next one crosses projects even after an answer.
func TestInboxInMainWindow(t *testing.T) {
	s := inboxFixture(t)
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op != "answer" {
			return rpc.Response{}, nil, false
		}
		s.push(func() { s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "按选择继续", Size: 1} })
		return rpc.Response{}, nil, true
	}
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "主对话已就绪")
	mustClick(t, tt, inboxTitle)
	waitText(t, tt, "4 件等你批阅")
	if tt.HasText("主对话已就绪") || tt.HasText("不该出现") || tt.HasText("归档的不该问") {
		t.Fatalf("page shows what is not its own: %q", tt.Texts())
	}
	mustClick(t, tt, "登录限流，商店")
	waitText(t, tt, "登录每分钟最多 5 次。")
	if !tt.HasText("4 件等你批阅") {
		t.Fatal("the page should stay beside an open task")
	}
	mustClick(t, tt, "就这样做")
	waitText(t, tt, "3 件等你批阅")
	mustClick(t, tt, "下一条")
	waitText(t, tt, "它出错停下了")
	if tt.HasText("登录每分钟最多 5 次。") {
		t.Fatal("the task of the other project should have replaced the first")
	}
	mustClick(t, tt, "上一条")
	waitText(t, tt, "登录每分钟最多 5 次。")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "登录每分钟最多 5 次。")
	waitText(t, tt, "3 件等你批阅")

	// A result can be accepted right here, in whichever project it is.
	mustClick(t, tt, "通过：首页改版")
	waitCond(t, tt, "status", func() bool { return len(s.callsOf("setStatus")) == 1 })
	if q := s.callsOf("setStatus")[0]; q.Project != "p" || q.Feature != "f2" || q.Status != "done" {
		t.Errorf("accepted the wrong task: %+v", q)
	}

	waitText(t, tt, "2 件等你批阅")
	waitGone(t, tt, "更新阶段…")

	// A main chat that waits leads to its project.
	mustClick(t, tt, "主对话，数据同步")
	waitText(t, tt, "同步的主对话")
	if tt.HasText("件等你批阅") {
		t.Error("the chat should have replaced the page")
	}
}

func TestInboxWindow(t *testing.T) {
	s := inboxFixture(t)
	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")
	mustClick(t, main.tt, inboxTitle)
	ta.waitText(main, "4 件等你批阅")
	mustClick(t, main.tt, "在新窗口中打开")
	win := ta.waitWindow(winAllTasks, "", "")
	ta.waitText(win, "4 件等你批阅")
	focused := win.focusCount
	mustClick(t, main.tt, "在新窗口中打开")
	ta.frame()
	if ta.openCount() != 2 || win.focusCount != focused+1 {
		t.Fatalf("a second click should focus the window: open=%d focus=%d", ta.openCount(), win.focusCount)
	}

	// A task opens in the window and leaves the main one alone.
	mustClick(t, win.tt, "修复图片加载，官网")
	ta.waitText(win, "它出错停下了")
	if main.tt.HasText("关闭任务") {
		t.Error("opening a task in the window changed the main window")
	}
	mustClick(t, win.tt, "返回任务列表")
	ta.waitText(win, "4 件等你批阅")

	// It outlives the main window and goes on by itself.
	main.closeNow()
	ta.frame()
	s.push(func() { s.live["u1"] = rpc.Live{Thread: "u1", State: "working", Step: "重试"} })
	ta.waitText(win, "3 件等你批阅")

	// A main chat has its place in the main window.
	mustClick(t, win.tt, "主对话，数据同步")
	ta.waitText(ta.waitWindow(winMain, "", ""), "同步的主对话")
}

func TestInboxLooks(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		s := inboxFixture(t)
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "主对话已就绪")
		saveShot(t, tt, "inbox-"+mode+"-sidebar")
		mustClick(t, tt, inboxTitle)
		waitText(t, tt, "4 件等你批阅")
		saveShot(t, tt, "inbox-"+mode+"-1360")
		mustClick(t, tt, "登录限流，商店")
		waitText(t, tt, "登录每分钟最多 5 次。")
		saveShot(t, tt, "inbox-"+mode+"-1360-task")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(250 * time.Millisecond)
		tt.Resize(760, 860)
		waitText(t, tt, "4 件等你批阅")
		saveShot(t, tt, "inbox-"+mode+"-760")

		ta, main := openTestApp(t, inboxFixture(t), opt)
		ta.waitText(main, "登录限流")
		win := ta.app.openAllTasksWindow()
		_ = win
		tw := ta.waitWindow(winAllTasks, "", "")
		ta.waitText(tw, "4 件等你批阅")
		saveShot(t, tw.tt, "inbox-"+mode+"-window")

		quiet := multiWindowFixture(t)
		quiet.live["t1"] = rpc.Live{Thread: "t1", State: "working"}
		quiet.state.Projects[0].Features[1].Status = "done"
		none := openTestUI(t, quiet, 1360, 860, opt)
		waitText(t, none, "主对话已就绪")
		mustClick(t, none, inboxTitle)
		waitText(t, none, "现在没有要你批阅的")
		saveShot(t, none, "inbox-"+mode+"-none")
	})
}
