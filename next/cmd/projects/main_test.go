package main

import (
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/next/internal/projects"
)

func TestProjectUI(t *testing.T) {
	api := &fakeRPC{t: t}
	tt := api.open()
	defer tt.Close()
	wait := func(text string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !tt.HasExactText(text) {
			if time.Now().After(deadline) || tt.HasText("失败") {
				t.Fatalf("等待 %q，当前界面 %q", text, tt.Texts())
			}
			runtime.Gosched()
			tt.Frame()
		}
	}
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%v，当前界面 %q", err, tt.Texts())
		}
	}
	input := func(field, value string) {
		t.Helper()
		click(field)
		tt.Type(value)
	}
	wait("添加 dev 项目")
	click("添加项目")
	wait("请选择目录或粘贴完整的绝对路径。")
	click("关闭提示")
	click("选择目录…")
	wait("work")
	click("work")
	wait("/home/dev/work")
	click("上级目录")
	wait("work")
	click("work")
	wait("/home/dev/work")
	click("使用此目录")
	input("项目名称", "远程工作台")
	click("添加项目")
	wait("新增需求")
	click("项目设置")
	input("项目指令", "保持中文界面")
	input("项目记忆", "使用远程存储")
	click("保存设置")
	wait("新增需求")
	click("新增需求")
	input("需求标题", "优化目录选择")
	input("需求描述", "支持粘贴完整路径")
	click("创建需求")
	wait("需求详情")
	click("进行中")
	wait("进行中    1")
	if dest := os.Getenv("SIU_SCREENSHOT"); dest != "" {
		tt.Advance(time.Second)
		file, err := os.Create(dest)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, tt.Image())
		if closeErr := file.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	tt.Resize(760, 630)
	click("返回看板")
	click("优化目录选择")
	click("编辑需求")
	input("需求描述", "。")
	click("保存需求")
	wait("需求详情")
	state := api.snapshot().State
	if len(state.Projects) != 1 || len(state.Projects[0].Features) != 1 {
		t.Fatalf("项目或需求未保存 %+v", state)
	}
	p := state.Projects[0]
	f := p.Features[0]
	if p.Root != "/home/dev/work" || p.ID != state.Active || p.Name != "远程工作台" || p.Instructions != "保持中文界面" || p.Memory != "使用远程存储" || f.Title != "优化目录选择" || f.Status != "doing" || f.Notes == "支持粘贴完整路径" || len(f.Threads) != 0 {
		t.Fatalf("保存内容不符 %+v", p)
	}
	tt.Resize(1280, 820)
	click("项目设置")
	click("归档项目")
	wait("已归档 · 点击恢复")
	click("远程工作台")
	wait("dev 项目")
	wait("仅启动")
	click("需求看板")
	wait("需求详情")
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Errorf("未跟踪的信号 %v", reads)
	}
}

func TestThreadDrafts(t *testing.T) {
	const first, second, token = "first01", "second02", "invalid!private-pane"
	p := projects.Project{ID: "a", Name: "临时项目", Root: "/remote/a", Instructions: "中文指令", Memory: "本地记忆", Features: []projects.Feature{{ID: "f", Title: "需求甲", Notes: "说明甲", Status: "todo", Threads: []projects.Thread{{ID: first, Agent: "codex", Pane: token}, {ID: second, Agent: "pi", Pane: token + "2"}}}}}
	api := &fakeRPC{t: t, state: projects.State{Projects: []projects.Project{p}}}
	tt := api.open()
	defer tt.Close()
	deadline := time.Now().Add(5 * time.Second)
	for !tt.HasText("仅启动") && time.Now().Before(deadline) {
		runtime.Gosched()
		tt.Frame()
	}
	click := func(text string) {
		t.Helper()
		if err := tt.Click(text); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
	}
	a, b := "01   Codex  ·  "+first[:6], "02   Pi  ·  "+second[:6]
	click("需求看板")
	click(a)
	click("消息草稿")
	tt.Type("已有草稿")
	click("插入需求与项目上下文")
	const draft = "已有草稿\n\n需求标题\n需求甲\n\n需求说明\n说明甲\n\n项目指令\n中文指令\n\n项目记忆\n本地记忆"
	if !tt.HasExactText(draft) || tt.HasText(token) {
		t.Fatalf("上下文或线程展示异常 %q", tt.Texts())
	}
	click("终端")
	click("刷新")
	click(b)
	if tt.HasText("已有草稿") || tt.HasText("中断 Ctrl+C") || tt.HasText(token) {
		t.Fatalf("线程切换后存在残留 %q", tt.Texts())
	}
	click(a)
	if !tt.HasExactText(draft) || !tt.HasText("中断 Ctrl+C") {
		t.Fatalf("未恢复原线程草稿或终端 %q", tt.Texts())
	}
	click("＋ 新增项目")
	click("项目目录")
	tt.Type("/remote/b")
	click("项目名称")
	tt.Type("另一项目")
	click("添加项目")
	for !tt.HasText("仅启动") && time.Now().Before(deadline) {
		runtime.Gosched()
		tt.Frame()
	}
	if !tt.HasText("仅启动") || tt.HasText("已有草稿") || tt.HasText("需求甲") || tt.HasText("读取失败") {
		t.Fatalf("切换项目后存在残留 %q", tt.Texts())
	}
	click("临时项目")
	for !tt.HasText("临时项目  ·  主对话") && time.Now().Before(deadline) {
		runtime.Gosched()
		tt.Frame()
	}
	click("需求看板")
	click(a)
	if !tt.HasExactText(draft) {
		t.Fatal("切回原项目后草稿丢失")
	}
}
