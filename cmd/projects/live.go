package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo"
)

const outdated = "dev 上的 SuperIU 服务需要更新，暂时看不到线程状态，也不能派工。请在 dev 上安装新版 superiud。"

var stateNames = map[string]string{
	"starting": "正在启动", "working": "正在做", "needs_you": "需要你", "done": "有结果，等你看",
	"idle": "空闲", "error": "出错停了", "ended": "已退出", "unknown": "看不出来，请看终端",
}

func stateText(v rpc.Live) string {
	text := stateNames[v.State]
	switch {
	case text == "":
		return "状态未知"
	case v.State == "working" && v.Step != "":
		return text + " · " + v.Step
	case v.State == "needs_you" && v.Ask != nil && v.Ask.Question != "":
		return text + " · " + v.Ask.Question
	case v.State == "needs_you" && v.Terminal:
		return text + " · 请打开终端"
	}
	return text
}

// pageStateText omits the question when an ask card sits right below it.
func pageStateText(v rpc.Live) string {
	if v.State == "needs_you" {
		return stateNames[v.State]
	}
	return stateText(v)
}

// threadMark is the drawn state of one thread.
func threadMark(state string) string {
	switch state {
	case "needs_you":
		return "needs"
	case "working", "starting":
		return "doing"
	case "error":
		return "error"
	case "ended":
		return "stopped"
	case "done":
		return "review"
	}
	return "todo"
}

// status reads one thread's live view and follows it.
func (a *app) status(thread string) rpc.Live { return a.live.Get()[thread] }

// watch keeps one request open for the whole app. superiud answers it as soon
// as something changes, so nothing is polled while all threads are quiet.
func (a *app) watch(cursor string) {
	if a.watching {
		return
	}
	a.watching = true
	var next func(string)
	next = func(cursor string) {
		a.call(rpc.Request{Op: "watch", Cursor: cursor}, func(res rpc.Response, err error) {
			if err != nil || res.Cursor == "" {
				a.after(3*time.Second, func() {
					if !a.closed {
						next("")
					}
				})
				return
			}
			a.install(res)
			next(res.Cursor)
		})
	}
	next(cursor)
}

func (a *app) anyActive() bool {
	for _, w := range a.windows {
		if !w.closed && w.ctx != nil && w.ctx.WindowActive().Peek() {
			return true
		}
	}
	return false
}

// announce tells the user about what now waits for them, while no SuperIU
// window is in the foreground. Nothing else makes a sound.
func (a *app) announce(old, now projects.State, before, after map[string]rpc.Live) {
	if a.notify == nil || a.anyActive() {
		return
	}
	for _, p := range now.Projects {
		if p.Archived {
			continue
		}
		was, _ := find(old, p.ID)
		tell := func(thread, title string) {
			v := after[thread]
			if v.State != "needs_you" || before[thread].State == "needs_you" && sameAsk(before[thread], v) {
				return
			}
			body := "请打开终端处理"
			if v.Ask != nil && v.Ask.Question != "" {
				body = v.Ask.Question
			}
			a.notify("ask:"+thread, title+" 需要你", body, func() { a.reveal(p.ID, thread) })
		}
		leadName := p.Name + " 的主对话"
		if p.Home {
			leadName = "SuperIU 助手"
		}
		tell(p.PrimaryID, leadName)
		if p.NextID != "" && p.NextID != p.PrimaryID {
			tell(p.NextID, leadName)
		}
		for _, f := range p.Features {
			if f.Archived {
				continue
			}
			for _, t := range f.Threads {
				if t.ID != p.PrimaryID {
					tell(t.ID, f.Title)
				}
			}
			if o, ok := taskOf(was, f.ID); ok && f.Status == "review" && o.Status != "review" && len(f.Threads) > 0 {
				a.notify("review:"+f.ID, f.Title+" 做完了一轮", "等你验收", func() { a.reveal(p.ID, f.Threads[len(f.Threads)-1].ID) })
			}
		}
		if p.Held == "loop" && was.Held != "loop" {
			title, body := p.Name+" 暂停了", "连续多次都是线程回报在推动，等你说一句"
			if p.Home {
				title, body = "SuperIU 助手 暂停了", "连续多次都是项目回报在推动，等你说一句"
			}
			a.notify("held:"+p.ID, title, body, func() { a.reveal(p.ID, p.PrimaryID) })
		}
	}
}

func sameAsk(a, b rpc.Live) bool {
	return a.Ask == nil && b.Ask == nil || a.Ask != nil && b.Ask != nil && a.Ask.ID == b.Ask.ID
}

// reveal brings the task's own window to front if open; otherwise it focuses
// (or reopens) the main window and expands the task there.
func (a *app) reveal(project, thread string) {
	p, ok := find(a.state.Peek(), project)
	if !ok {
		return
	}
	taskID := ""
	if p.PrimaryID != thread {
		if owner := p.Owner(thread); owner != nil {
			taskID = owner.ID
			if w := a.taskWins[project+"/"+taskID]; w != nil && !w.closed {
				w.focus()
				return
			}
		}
	}
	m := a.mainWin
	if m == nil || m.closed {
		m = a.openMainWindow()
	}
	if m == nil {
		return
	}
	m.focus()
	m.reveal(project, taskID)
}

func notify(id, title, body string, open func()) {
	if !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	n.OnClick(func() { open(); n.Close() })
	go n.Show() // The first one waits for the user's permission.
}

func ago(now time.Time, ms int64) string {
	if ms == 0 {
		return ""
	}
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	}
	return fmt.Sprintf("%d 天前", int(d.Hours()/24))
}

func threadUrgent(v rpc.Live) bool {
	return v.State == "needs_you" || v.State == "error" || slices.ContainsFunc(v.Queue, func(m projects.Outgoing) bool { return m.State == "uncertain" })
}

// urgent reports whether a task waits for the user.
func urgent(f projects.Feature, live map[string]rpc.Live) bool {
	return slices.ContainsFunc(f.Threads, func(t projects.Thread) bool { return threadUrgent(live[t.ID]) })
}
