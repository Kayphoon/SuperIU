package main

import (
	"maps"
	"reflect"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

const outdated = "dev 上的 SuperIU 服务需要更新，暂时看不到线程状态。请在 dev 上安装新版 superiud。"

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

func newLiveSignal() *ui.Signal[map[string]rpc.Live] {
	return ui.NewSignalFunc(map[string]rpc.Live{}, func(a, b map[string]rpc.Live) bool {
		return maps.EqualFunc(a, b, func(x, y rpc.Live) bool { return reflect.DeepEqual(x, y) })
	})
}

// status reads one thread's live view and tracks it.
func (w *workspace) status(thread string) rpc.Live { return w.live.Get()[thread] }

func (w *workspace) threadText(t projects.Thread) string {
	return agentNames[t.Agent] + " · " + stateText(w.status(t.ID))
}

// featureText is what matters most among a feature's threads.
func (w *workspace) featureText(f projects.Feature) string {
	live := w.live.Get()
	for _, state := range []string{"needs_you", "error", "working", "starting", "done"} {
		for _, t := range f.Threads {
			if live[t.ID].State == state {
				return stateText(live[t.ID])
			}
		}
	}
	return ""
}

// watch keeps one request open. superiud answers it as soon as something
// changes, so nothing is polled while all threads are quiet.
func (w *workspace) watch(cursor string) {
	if w.watching {
		return
	}
	w.watching = true
	var next func(string)
	next = func(cursor string) {
		go func() {
			res, err := w.api.Call(rpc.Request{Op: "watch", Cursor: cursor})
			w.ctx.Post(func() {
				if w.closed {
					return
				}
				w.connected(err)
				if err != nil || res.Cursor == "" {
					w.ctx.After(3*time.Second, func() { next("") })
					return
				}
				w.live.Set(res.Live)
				next(res.Cursor)
			})
		}()
	}
	next(cursor)
}
