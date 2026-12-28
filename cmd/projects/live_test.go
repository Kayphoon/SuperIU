package main

import (
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func TestLiveStates(t *testing.T) {
	api := &fakeRPC{t: t, push: make(chan struct{}), state: projects.State{Projects: []projects.Project{{ID: "p", Name: "项目", Features: []projects.Feature{
		{ID: "f", Title: "需求甲", Status: "doing", Threads: []projects.Thread{{ID: "one", Agent: "claude"}, {ID: "two", Agent: "pi"}}},
	}}}}}
	_, click, wait := remoteUI(t, api)
	wait("仅启动")
	click("需求看板")
	wait("状态未知")
	api.show(map[string]rpc.Live{"one": {Thread: "one", State: "working", Step: "读 a.go"}, "two": {Thread: "two", State: "done"}})
	wait("正在做 · 读 a.go")
	wait("有结果，等你看")
	api.show(map[string]rpc.Live{"one": {Thread: "one", State: "working"}, "two": {Thread: "two", State: "needs_you", Ask: &harness.Ask{Question: "旧入口要保留吗？"}}})
	wait("需要你 · 旧入口要保留吗？")
	for _, q := range api.history() {
		if q.Op != "snapshot" {
			t.Fatal("a status change caused a request", q)
		}
	}
}

func TestOldServer(t *testing.T) {
	api := &fakeRPC{t: t, state: projects.State{Projects: []projects.Project{{ID: "p", Name: "项目"}}}}
	api.before = func(q rpc.Request) (rpc.Response, error, bool) {
		res := api.snapshot()
		res.Protocol, res.Cursor = 0, ""
		return res, nil, q.Op == "snapshot"
	}
	_, _, wait := remoteUI(t, api)
	wait("服务需要更新")
}
