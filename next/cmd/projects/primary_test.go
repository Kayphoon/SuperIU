package main

import (
	"image/png"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/next/internal/projects"
	"github.com/Kayphoon/SuperIU/next/internal/rpc"
)

func TestPrimaryUI(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	api := &fakeRPC{t: t, state: projects.State{Active: "a", Projects: []projects.Project{
		{ID: "a", Name: "项目甲", Root: "/remote/a", Instructions: "规则", Memory: "记忆"},
	}}}
	snapshot := func() projects.Project { return api.snapshot().State.Projects[0] }
	var starts, sends atomic.Int32
	var expired atomic.Bool
	api.before = func(q rpc.Request) (rpc.Response, error, bool) {
		switch q.Op {
		case "start":
			n := starts.Add(1)
			want := map[int32]string{1: "codex", 2: "codex", 3: "pi", 4: "agy", 5: "claude"}[n]
			if q.Project != "a" || q.Agent != want || (q.Feature != "") != (n == 4) || (n <= 2 && q.Text != "第一条") || (n > 2 && q.Text != "") {
				t.Errorf("unexpected launch %+v", q)
			}
			if n == 1 {
				return rpc.Response{Error: "thread start failed"}, nil, true
			}
		case "send":
			sends.Add(1)
			if q.Thread != "chat01" || q.Text != "第一条" {
				t.Errorf("unexpected send %+v", q)
			}
		case "messages":
			if expired.Load() && q.Thread == "chat05" {
				return rpc.Response{Error: "会话已失效"}, nil, true
			}
		}
		return rpc.Response{}, nil, false
	}
	api.after = func(q rpc.Request, res *rpc.Response) {
		if q.Op == "start" && starts.Load() == 2 {
			res.Error = "thread saved, first message delivery uncertain"
		}
	}
	open := api.open
	tt := open()
	defer func() { tt.Close() }()
	wait := func(text string) {
		t.Helper()
		end := time.Now().Add(4 * time.Second)
		for !tt.HasText(text) {
			if time.Now().After(end) {
				t.Fatalf("waiting for %q in %q", text, tt.Texts())
			}
			runtime.Gosched()
			tt.Frame()
		}
	}
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
	}
	typeDraft := func(text string) { click("消息草稿"); tt.Type(text) }
	wait("暂无需求")
	if tt.HasText("切换会话") || tt.HasText("选择执行器") {
		t.Fatal(tt.Texts())
	}
	click("Codex")
	wait("用 Codex 开始对话")
	if dest := os.Getenv("SIU_PRIMARY_SCREENSHOT"); dest != "" {
		tt.Advance(time.Second)
		file, err := os.Create(dest)
		must(err)
		err = png.Encode(file, tt.Image())
		must(file.Close())
		must(err)
	}
	typeDraft("第一条")
	click("需求看板")
	wait("项目看板")
	click("主对话")
	wait("第一条")
	wait("用 Codex 开始对话")
	if starts.Load() != 0 || sends.Load() != 0 {
		t.Fatal("silent launch")
	}
	click("发送")
	wait("执行器启动失败")
	wait("第一条")
	click("发送")
	wait("无法确认首条消息是否送达")
	wait("第一条")
	p := snapshot()
	if len(p.Features) != 0 || len(p.ProjectThreads) != 1 || sends.Load() != 0 {
		t.Fatal(p)
	}
	click("发送")
	deadline := time.Now().Add(4 * time.Second)
	for tt.HasText("第一条") && time.Now().Before(deadline) {
		runtime.Gosched()
		tt.Frame()
	}
	if tt.HasText("第一条") || sends.Load() != 1 || starts.Load() != 2 {
		t.Fatal(tt.Texts())
	}
	click("插入项目上下文")
	wait("项目指令\n规则\n\n项目记忆\n记忆")
	click("新建主对话")
	click("Pi")
	typeDraft("暂存")
	click("仅启动")
	wait("记录 chat02")
	wait("暂存")
	click("切换会话")
	click("Codex  ·  " + p.PrimaryID[:6])
	wait("记录 chat01")
	wait("项目记忆\n记忆")
	click("新增需求")
	click("需求标题")
	tt.Type("需求甲")
	click("创建需求")
	wait("需求详情")
	click("＋ agy")
	wait("记录 chat05")
	typeDraft("同一草稿")
	click("终端")
	wait("终端 chat05")
	click("设为主对话")
	wait("项目甲  ·  主对话")
	wait("同一草稿")
	wait("终端 chat05")
	p = snapshot()
	if len(p.ProjectThreads) != 2 || len(p.Features[0].Threads) != 1 || p.PrimaryID != p.Features[0].Threads[0].ID {
		t.Fatal(p)
	}
	click("＋ 新增项目")
	click("项目目录")
	tt.Type("/remote/b")
	click("项目名称")
	tt.Type("项目乙")
	click("添加项目")
	wait("项目乙  ·  主对话")
	if tt.HasText("同一草稿") || tt.HasText("chat05") {
		t.Fatal(tt.Texts())
	}
	click("项目甲")
	wait("同一草稿")
	click("项目设置")
	click("归档项目")
	wait("已归档 · 点击恢复")
	click("项目甲")
	wait("同一草稿")
	tt.Close()
	tt = open()
	wait("记录 chat05")
	tt.Resize(760, 630)
	click("需求看板")
	click("需求甲")
	wait("需求详情")
	click("主对话")
	wait("记录 chat05")
	expired.Store(true)
	click("刷新")
	wait("会话已失效")
	click("新建主对话")
	click("仅启动")
	wait("记录 chat10")
	click("切换会话")
	wait("agy  ·  " + p.PrimaryID[:6])
	wait("Pi  ·  " + p.ProjectThreads[1].ID[:6])
	if starts.Load() != 5 || sends.Load() != 1 || len(tt.Untracked()) > 0 {
		t.Fatalf("starts %d sends %d untracked %v", starts.Load(), sends.Load(), tt.Untracked())
	}
}
