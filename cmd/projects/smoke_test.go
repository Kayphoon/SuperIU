package main

import (
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

type cannedRPC func(rpc.Request) rpc.Response

func (c cannedRPC) Call(q rpc.Request) (rpc.Response, error) {
	if q.Op == "watch" {
		select {}
	}
	return c(q), nil
}

// The window opens, a click on a task opens its page in place, and going back
// shows the list again.
func TestSmoke(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	p := projects.Project{
		ID: "p", Name: "商店", Root: "/work/shop", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude", Model: "claude-opus-4", Led: true}},
		Leads:          []projects.Lead{{Thread: "lead", At: now - 30*60*1000, Briefed: true}},
		Features: []projects.Feature{
			{ID: "f1", Title: "为移动端与桌面端登录接口补充滑动窗口限流策略", Status: "doing", UpdatedAt: now - 4*60*1000, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Model: "gpt-6.3-astra", Parent: "lead", CreatedAt: now - 25*60*1000, Branch: "superiu/1", Dir: "/trees/1"}}},
			{ID: "f2", Title: "首页改版与深色模式标题间距统一", Status: "review", UpdatedAt: now - 10*60*1000, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "agy", Parent: "lead", CreatedAt: now - 24*60*1000}}},
			{ID: "f3", Title: "健康检查日志补齐", Status: "done", UpdatedAt: now - 2*60*60*1000, Threads: []projects.Thread{{ID: "t3", N: 3, Agent: "pi", Parent: "lead", CreatedAt: now - 3*60*60*1000}}},
		},
	}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 9},
		"t1": {
			Thread: "t1", State: "needs_you",
			Todos: []harness.Todo{{Text: "读代码", State: "done"}, {Text: "改登录", State: "working"}},
			Ask: &harness.Ask{
				ID: "a", Question: "旧入口要保留吗？",
				Options: []harness.Option{{Label: "保留", Recommended: true}, {Label: "去掉"}, {Label: "Type something", Write: true}},
			},
		},
		"t2": {Thread: "t2", State: "done", Reply: "标题改大了，构建通过。"},
		"t3": {Thread: "t3", State: "done", Reply: "日志已补齐。"},
	}
	api := cannedRPC(func(q rpc.Request) rpc.Response {
		switch q.Op {
		case "snapshot":
			return rpc.Response{State: &projects.State{Active: "p", Projects: []projects.Project{p}}, Revision: "1", Protocol: rpc.Protocol, Cursor: "c:1", Live: live}
		case "messages":
			if q.Thread != "lead" {
				return rpc.Response{Error: "no unambiguous current session record"}
			}
			return rpc.Response{Reset: true, Next: "n", Messages: []harness.Message{
				{ID: "1", Role: "user", Text: "加上登录限流，再把首页标题改大", At: now - 30*60*1000},
				{ID: "2", Role: "tool", Kind: "read", Title: "读 a.go", At: now - 29*60*1000},
				{ID: "3", Role: "tool", Kind: "run", Title: "运行 superiud lead start", At: now - 28*60*1000},
				{ID: "4", Role: "assistant", Text: "派了**两条**线程。\n\n```go\nlimit := ratelimit.New(5, time.Minute)\n```\n\n| 任务 | 状态 |\n| --- | --- |\n| 登录限流 | 需要你 |\n| 首页改版 | 待验收 |", At: now - 10*60*1000},
			}}
		case "screen":
			return rpc.Response{Text: "$ codex"}
		case "task":
			return rpc.Response{Task: &rpc.Task{Summary: "登录每分钟最多 5 次。", Outputs: []rpc.Output{{Thread: "t1", Path: "src/login.go", Kind: "code", Status: "changed", Added: 12, Removed: 3, Preview: "+limit := 5"}}}}
		}
		return rpc.Response{}
	})
	tt := ui.NewTester(func() { render(api, nil) }, 1360, 860)
	defer tt.Close()
	wait := func(text string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !tt.HasText(text); tt.Frame() {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %q", text, tt.Texts())
			}
			runtime.Gosched()
		}
	}
	shot := func(name string) {
		if dir := os.Getenv("SIU_SCREENSHOTS"); dir != "" {
			tt.Advance(time.Second)
			f, err := os.Create(dir + "/" + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	wait("读了 1 个文件，跑了 1 条命令")
	wait("需要你")
	shot("smoke-list")
	if err := tt.Click("为移动端与桌面端登录接口补充滑动窗口限流策略"); err != nil {
		t.Fatal(err)
	}
	wait("较早的几步")
	wait("src/login.go")
	shot("smoke-task")
	if err := tt.Click("返回任务列表"); err != nil {
		t.Fatal(err)
	}
	wait("待验收  1")
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
