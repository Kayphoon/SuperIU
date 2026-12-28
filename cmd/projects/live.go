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

// status reads one thread's live view and follows it.
func (w *workspace) status(thread string) rpc.Live { return w.live.Get()[thread] }

// watch keeps one request open. superiud answers it as soon as something
// changes, so nothing is polled while all threads are quiet.
func (w *workspace) watch(cursor string) {
	if w.watching {
		return
	}
	w.watching = true
	var next func(string)
	next = func(cursor string) {
		w.call(rpc.Request{Op: "watch", Cursor: cursor}, func(res rpc.Response, err error) {
			if err != nil || res.Cursor == "" {
				w.ctx.After(3*time.Second, func() {
					if !w.closed {
						next("")
					}
				})
				return
			}
			w.install(res)
			next(res.Cursor)
		})
	}
	next(cursor)
}

// announce tells the user about what now waits for them, while they look at
// something else. Nothing else makes a sound.
func (w *workspace) announce(old, now projects.State, before, after map[string]rpc.Live) {
	if w.notify == nil || w.ctx.WindowActive().Peek() {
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
			w.notify("ask:"+thread, title+" 需要你", body, func() { w.reveal(p.ID, thread) })
		}
		tell(p.PrimaryID, p.Name+" 的主对话")
		if p.NextID != "" && p.NextID != p.PrimaryID {
			tell(p.NextID, p.Name+" 的主对话")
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
				w.notify("review:"+f.ID, f.Title+" 做完了一轮", "等你验收", func() { w.reveal(p.ID, f.Threads[len(f.Threads)-1].ID) })
			}
		}
		if p.Held == "loop" && was.Held != "loop" {
			w.notify("held:"+p.ID, p.Name+" 暂停了", "连续多次都是线程回报在推动，等你说一句", func() { w.reveal(p.ID, p.PrimaryID) })
		}
	}
}

func sameAsk(a, b rpc.Live) bool {
	return a.Ask == nil && b.Ask == nil || a.Ask != nil && b.Ask != nil && a.Ask.ID == b.Ask.ID
}

// reveal opens the place where a thread can be dealt with.
func (w *workspace) reveal(project, thread string) {
	if w.selected.Peek() != project {
		w.selectProject(project)
		if w.selected.Peek() != project {
			return
		}
	}
	if f := w.peek(); f.PrimaryID != thread {
		if owner := f.Owner(thread); owner != nil {
			w.openTask(owner.ID)
		}
	}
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
