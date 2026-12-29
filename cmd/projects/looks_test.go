package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func bothModes(t *testing.T, test func(t *testing.T, mode string, opt ui.TesterOptions)) {
	for _, dark := range []bool{false, true} {
		mode := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(mode, func(t *testing.T) { test(t, mode, ui.TesterOptions{Dark: dark}) })
	}
}

func samplePicture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := range 360 {
		for x := range 640 {
			c := color.RGBA{255, 255, 255, 255}
			if y < 48 || x > 60 && x < 580 && y > 100 && y < 130 || (x-60)%180 < 160 && x > 60 && x < 580 && y > 170 && y < 320 {
				c = color.RGBA{93, 64, 123, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// A thread that broke, one that ended and one that waits for an answer never
// look or read the same.
func TestStoppedStates(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		now := time.Unix(1_000_000, 0).UnixMilli()
		s := multiWindowFixture(t)
		s.state.Projects = append(s.state.Projects, projects.Project{ID: "q", Name: "官网", Root: "/site"}, projects.Project{ID: "r", Name: "数据同步", Root: "/sync", PrimaryID: "lead2", ProjectThreads: []projects.Thread{{ID: "lead2", Agent: "pi"}}})
		s.live["lead2"] = rpc.Live{Thread: "lead2", State: "needs_you", Terminal: true}
		s.state.Projects[0].Features = append(s.state.Projects[0].Features,
			projects.Feature{ID: "f3", Title: "清理旧配置", Notes: "删掉过期的环境变量开关", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t3", N: 3, Agent: "pi", Branch: "superiu/3"}}},
			projects.Feature{ID: "f4", Title: "补齐退出日志", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t4", N: 4, Agent: "codex"}}},
			projects.Feature{ID: "f5", Title: "整理发布说明", Status: "todo", UpdatedAt: now},
		)
		s.live["t3"] = rpc.Live{Thread: "t3", State: "error", Reply: "模型服务返回 529，重试三次后停下。",
			Todos: []harness.Todo{{Text: "找出没人读的开关", State: "done"}, {Text: "逐个删掉并跑测试", State: "working"}, {Text: "更新部署文档", State: "todo"}}}
		s.live["t4"] = rpc.Live{Thread: "t4", State: "ended", Reply: "日志加到一半。"}
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "出错停了 · 模型服务返回 529，重试三次后停下。")
		mustClick(t, tt, "清理旧配置")
		waitText(t, tt, "它出错停下了")
		if !tt.HasExactText("出错停了") || tt.HasExactText("需要你 · ") {
			t.Errorf("page does not name the error: %q", tt.Texts())
		}
		saveShot(t, tt, "state-"+mode+"-error")
		mustClick(t, tt, "返回任务列表")
		mustClick(t, tt, "补齐退出日志")
		waitText(t, tt, "这条会话已退出")
		saveShot(t, tt, "state-"+mode+"-ended")
		mustClick(t, tt, "恢复")
		waitCond(t, tt, "revive", func() bool { return len(s.callsOf("revive")) == 1 })
		mustClick(t, tt, "返回任务列表")
		mustClick(t, tt, "整理发布说明")
		waitText(t, tt, "交给谁做")
		saveShot(t, tt, "state-"+mode+"-todo")
		s.setOffline(true)
		waitText(t, tt, "和 dev 断开了")
		mustClick(t, tt, "关闭任务")
		saveShot(t, tt, "state-"+mode+"-offline")
	})
}

// Added and removed lines keep their signs apart from the code, and each has
// a background of its own.
func TestDiffAndPicture(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		s := multiWindowFixture(t)
		s.tasks["f2"] = &rpc.Task{
			Summary: "首页标题和定价卡片按新间距重排，深色下的对比度补齐了。",
			Outputs: []rpc.Output{
				{Thread: "t2", Path: "shots/home.png", Kind: "image", Status: "added"},
				{Thread: "t2", Path: "web/home.css", Kind: "code", Status: "changed", Added: 4, Removed: 2, Preview: "-  font-size: 28px;\n-  margin: 12px;\n+  font-size: 32px;\n+  margin: 16px 0;"},
				{Thread: "t2", Path: "docs/间距.md", Kind: "doc", Status: "new", Preview: "# 间距\n只用 4 的倍数。"},
			},
		}
		s.outputs["shots/home.png"] = rpc.Response{Kind: "image", Data: samplePicture()}
		s.outputs["web/home.css"] = rpc.Response{Kind: "diff", Text: "diff --git a b\n@@ -10,7 +10,9 @@ .hero-title {\n   color: var(--ink);\n-  font-size: 28px;\n-  margin: 12px;\n+  font-size: 32px;\n+  margin: 16px 0;\n+  line-height: 1.25;\n+  letter-spacing: -.02em;\n }\n@@ -40,3 +42,3 @@ .price {\n-  gap: 14px;\n+  gap: 16px;\n   display: grid;"}
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "首页改版")
		mustClick(t, tt, "首页改版")
		waitText(t, tt, "web/home.css")
		waitCond(t, tt, "picture", func() bool { _, ok := tt.Find("看大图"); return ok })
		saveShot(t, tt, "work-"+mode+"-review")
		mustClick(t, tt, "web/home.css")
		waitText(t, tt, "font-size: 32px;")
		if !tt.HasExactText("−") || !tt.HasExactText("+") {
			t.Errorf("signs are not apart from the code: %q", tt.Texts())
		}
		saveShot(t, tt, "work-"+mode+"-diff")
		mustClick(t, tt, "返回任务页")
		waitText(t, tt, "标为已完成")
		mustClick(t, tt, "标为已完成")
		waitCond(t, tt, "status", func() bool { return len(s.callsOf("setStatus")) == 1 })
		tt.Key(0, ui.KeyEscape)
		mustClick(t, tt, "登录限流")
		waitText(t, tt, "登录每分钟最多 5 次。")
		mustClick(t, tt, "打开对话")
		waitText(t, tt, "正在确认旧入口。")
		saveShot(t, tt, "work-"+mode+"-thread")
	})
}

func TestFormsAndFirstWords(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		s := multiWindowFixture(t)
		s.state.Projects = append(s.state.Projects, projects.Project{ID: "q", Name: "官网", Root: "/site"})
		s.screens["lead"] = "$ claude\n> 等待输入"
		tt := openTestUI(t, s, 1200, 860, opt)
		waitText(t, tt, "主对话已就绪")
		mustClick(t, tt, "换 agent")
		waitText(t, tt, "换主对话的 agent")
		saveShot(t, tt, "form-"+mode+"-switch")
		mustClick(t, tt, "取消")
		mustClick(t, tt, "终端")
		waitText(t, tt, "等待输入")
		saveShot(t, tt, "form-"+mode+"-terminal")
		mustClick(t, tt, "项目更多")
		if err := tt.ChooseMenuItem("项目设置"); err != nil {
			t.Fatal(err)
		}
		waitText(t, tt, "保存设置")
		saveShot(t, tt, "form-"+mode+"-settings")
		mustClick(t, tt, "取消")
		mustClick(t, tt, "官网")
		waitText(t, tt, "说目标，主对话来拆")
		saveShot(t, tt, fmt.Sprintf("form-%s-first", mode))
	})
}
