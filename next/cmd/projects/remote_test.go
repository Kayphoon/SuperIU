package main

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/next/internal/projects"
	"github.com/Kayphoon/SuperIU/next/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func remoteUI(t *testing.T, api *fakeRPC) (*ui.Tester, func(string), func(string)) {
	t.Helper()
	tt := api.open()
	t.Cleanup(tt.Close)
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
	}
	wait := func(text string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for !tt.HasText(text) {
			if time.Now().After(deadline) {
				t.Fatalf("等待 %q，当前界面 %q", text, tt.Texts())
			}
			runtime.Gosched()
			tt.Frame()
		}
	}
	return tt, click, wait
}

func TestReconnectSelectionAndConflict(t *testing.T) {
	api := &fakeRPC{t: t, state: projects.State{Active: "a", Projects: []projects.Project{
		{ID: "a", Name: "项目甲"}, {ID: "b", Name: "项目乙"},
	}}}
	api.before = func(q rpc.Request) (rpc.Response, error, bool) {
		if len(api.calls) == 1 {
			return rpc.Response{}, errors.New("模拟断线"), true
		}
		if q.Op == "update" {
			if q.Project != "b" || q.Revision != "v0" || q.Instructions != "未保存指令" {
				t.Errorf("unexpected edit %+v", q)
			}
			api.version++
			api.state.Projects[1].Name = "乙已更新"
			res := api.snapshot()
			res.Error = "revision conflict"
			return res, nil, true
		}
		return rpc.Response{}, nil, false
	}
	tt, click, wait := remoteUI(t, api)
	wait("dev · 连接失败")
	click("刷新项目")
	wait("项目甲  ·  主对话")
	click("项目乙")
	wait("项目乙  ·  主对话")
	click("项目设置")
	click("项目指令")
	tt.Type("未保存指令")
	click("项目甲")
	click("刷新项目")
	wait("编辑草稿尚未保存")
	wait("未保存指令")
	if calls := api.history(); len(calls) != 2 {
		t.Fatalf("切换或编辑触发了额外请求 %+v", calls)
	}
	click("保存设置")
	wait("项目版本冲突")
	wait("未保存指令")
	click("保存设置")
	wait("请先刷新项目")
	click("取消")
	click("刷新项目")
	wait("乙已更新  ·  主对话")
	if calls := api.history(); len(calls) != 4 || calls[3].Op != "snapshot" {
		t.Fatalf("冲突后存在重放 %+v", calls)
	}
	click("仅启动")
	wait("记录 chat02")
}

func TestSingleStartAndTerminal(t *testing.T) {
	api := &fakeRPC{t: t, state: projects.State{Projects: []projects.Project{{ID: "p", Name: "项目"}}}}
	api.before = func(q rpc.Request) (rpc.Response, error, bool) {
		switch q.Op {
		case "messages":
			return rpc.Response{Error: "no unambiguous current session record"}, nil, true
		case "key":
			if q != (rpc.Request{Op: "key", Project: "p", Thread: "chat01", Key: "enter"}) {
				t.Errorf("unexpected key %+v", q)
			}
			return rpc.Response{Error: "模拟按键错误"}, nil, true
		}
		return rpc.Response{}, nil, false
	}
	tt, click, wait := remoteUI(t, api)
	wait("仅启动")
	click("消息草稿")
	tt.Type("首发文本")
	click("发送")
	wait("暂时无法确认对话记录")
	wait("终端 chat01")
	if tt.HasText("首发文本") {
		t.Fatal("首发成功后未清除草稿")
	}
	click("终端")
	wait("终端 chat01")
	click("消息草稿")
	tt.Type("保留文本")
	click("回车")
	wait("模拟按键错误")
	wait("保留文本")
	starts := 0
	for _, q := range api.history() {
		switch q.Op {
		case "start":
			starts++
			if q != (rpc.Request{Op: "start", Project: "p", Text: "首发文本", Agent: "claude", Revision: "v0"}) {
				t.Fatalf("unexpected start %+v", q)
			}
		case "send":
			t.Fatal("首发重复发送")
		}
	}
	if starts != 1 {
		t.Fatalf("启动次数 %d", starts)
	}
}

func TestDelayedRefreshPreservesEdit(t *testing.T) {
	api := &fakeRPC{t: t, state: projects.State{Projects: []projects.Project{{ID: "p", Name: "项目"}}}}
	release := make(chan struct{})
	api.before = func(q rpc.Request) (rpc.Response, error, bool) {
		if len(api.calls) == 2 {
			<-release
		}
		return rpc.Response{}, nil, false
	}
	tt, click, wait := remoteUI(t, api)
	wait("仅启动")
	click("刷新项目")
	click("项目设置")
	click("项目记忆")
	tt.Type("刷新中的编辑")
	close(release)
	wait("编辑草稿尚未保存")
	wait("刷新中的编辑")
}
