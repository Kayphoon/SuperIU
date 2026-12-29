package server

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func (s *Server) homeBrief(p projects.Project) (id, text string) {
	id = rand.Text()[:10]
	command := s.Command
	if command == "" {
		command = "superiud"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s]\n以下由 SuperIU 自动附上。你是 SuperIU 助手，替用户看着所有项目。不要自己改文件、跑构建，也不要派子代理。", briefHead, id)
	section(&b, "在终端里运行的命令", fmt.Sprintf(`%[1]s lead projects                 项目一览
%[1]s lead status                   所有项目没完成的任务，等用户决定的排在前面
%[1]s lead status "项目名"          一个项目的完整状态
%[1]s lead tell "项目名" "话"       转给项目的主对话。还没有主对话时可加 --agent、--model、--effort，默认用 claude，已有主对话时不要加
%[1]s lead tell "项目名" --file - <<'EOF'
长的话写在这里。
EOF
%[1]s lead read "项目名" --limit 20 看主对话最近的消息
%[1]s lead read "项目名#3"          看项目的 3 号线程
%[1]s lead stop "项目名"            全部停止，只能由用户点继续
%[1]s lead remember "一句话"        记进你自己的记忆`, command))
	section(&b, "规矩", `- 用户问进展，先查再答，不凭记忆。
- 用户交代一件事，先判断属于哪个项目。明确就直接用 tell 转交，不用先问；真分不清才问一句。
- tell 里写清目标、范围和完成标准，那边看不到这段对话。怎么拆、派给谁由那个项目的主对话决定。
- 转完就结束这一轮，不反复查。项目静下来后会自动回报。
- 不替用户回答选择题，用户自己在任务页答。不替用户通过验收，任务算不算完成由用户点。
- 事情不属于任何现有项目时，告诉用户在侧栏点加号新增项目。`)
	section(&b, "现在的项目", s.overview(s.store.Snapshot()))
	section(&b, "助手指令", p.Instructions)
	section(&b, "助手记忆", p.Memory)
	section(&b, "整理出的记忆（后台模型自动归纳，和助手记忆冲突时以助手记忆为准）", p.Digest)
	section(&b, "记忆 MCP 工具", fmt.Sprintf(`- memory_read：随时读取你自己的助手记忆
- memory_add：新增一条助手记忆
- memory_edit：修改或整理助手记忆
（也可继续使用 %s lead remember "一句话"）`, command))
	if n := len(p.Leads); n > 1 {
		if old, ok := p.Thread(p.Leads[n-2].Thread); ok && old.ID != p.PrimaryID {
			section(&b, "你接手之前最近的对话", s.lastWords(p, old, 8, 1500))
		}
	}
	return id, b.String()
}

func (s *Server) overview(state projects.State) string {
	var lines []string
	for _, p := range state.Projects {
		if p.Home || p.Archived {
			continue
		}
		main := "还没有主对话"
		if t, ok := p.Thread(p.PrimaryID); ok {
			word := stateWords[s.view(t.ID).State]
			if word == "" {
				word = stateWords["unknown"]
			}
			main = engine(t) + " " + word
		}
		count := map[string]int{}
		waiting := 0
		for _, f := range p.Features {
			if f.Archived {
				continue
			}
			count[f.Status]++
			for _, t := range f.Threads {
				if s.view(t.ID).State == "needs_you" {
					waiting++
				}
			}
		}
		if p.Owner(p.PrimaryID) == nil && s.view(p.PrimaryID).State == "needs_you" {
			waiting++
		}
		hold := "未停止"
		if p.Held != "" {
			hold = "已停止"
		}
		lines = append(lines, fmt.Sprintf("%s：%s，待开始 %d，进行中 %d，待验收 %d，已完成 %d，等用户决定 %d，%s",
			p.Name, main, count["todo"], count["doing"], count["review"], count["done"], waiting, hold))
	}
	if len(lines) == 0 {
		return "还没有项目，请用户在侧栏点加号新增项目。"
	}
	return strings.Join(lines, "\n")
}

func (s *Server) unfinished(state projects.State) string {
	var b strings.Builder
	for _, p := range state.Projects {
		if p.Home || p.Archived {
			continue
		}
		var waiting, other []projects.Feature
		for _, f := range p.Features {
			if f.Archived || f.Status == "done" {
				continue
			}
			needsUser := false
			for _, t := range f.Threads {
				if s.view(t.ID).State == "needs_you" {
					needsUser = true
					break
				}
			}
			if needsUser {
				waiting = append(waiting, f)
			} else {
				other = append(other, f)
			}
		}
		p.Features = append(waiting, other...)
		section(&b, p.Name, s.board(p, false))
	}
	if b.Len() == 0 {
		return "没有未完成的任务。"
	}
	return strings.TrimSpace(b.String())
}

// Try the whole name first. A project can itself be called "shop#3".
func namedProject(state projects.State, item string, read bool) (projects.Project, string, error) {
	var names []string
	for _, p := range state.Projects {
		if p.Home || p.Archived {
			continue
		}
		if strings.EqualFold(p.Name, item) {
			return p, "", nil
		}
		names = append(names, p.Name)
	}
	if i := strings.LastIndexByte(item, '#'); read && i > 0 {
		p, _, err := namedProject(state, item[:i], false)
		if err == nil {
			return p, item[i:], nil
		}
	}
	if len(names) == 0 {
		return projects.Project{}, "", errors.New("还没有项目，请用户在侧栏点加号新增项目")
	}
	return projects.Project{}, "", fmt.Errorf("找不到项目「%s」，现有项目：%s", item, strings.Join(names, "、"))
}

func (s *Server) homeCommand(state projects.State, home projects.Project, q rpc.Request) rpc.Response {
	switch q.Event {
	case "start", "send":
		return rpc.Response{Error: "SuperIU 助手不能派线程，请用 lead tell 转交给项目的主对话"}
	case "projects":
		return rpc.Response{Text: s.overview(state)}
	case "status":
		if q.Item == "" {
			return rpc.Response{Text: s.unfinished(state)}
		}
	case "tell":
		// After a restart a project may have been renamed, even replaced
		// under the old name. A retry still belongs to the original Ask.
		if q.RequestID != "" {
			for _, p := range state.Projects {
				if p.Ask(q.RequestID) != nil {
					return told(p)
				}
			}
		}
	case "read", "stop":
	default:
		return rpc.Response{Error: "没有这个命令"}
	}
	p, item, err := namedProject(state, q.Item, q.Event == "read")
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	switch q.Event {
	case "status":
		text := s.board(p, true)
		if text == "" {
			text = "还没有任务。"
		}
		return rpc.Response{Text: text}
	case "read":
		t, ok := p.Thread(p.PrimaryID)
		if item != "" {
			if _, t, ok = numbered(p, item); !ok {
				return rpc.Response{Error: "这个项目没有这个编号"}
			}
		} else if !ok {
			return rpc.Response{Error: "这个项目还没有主对话"}
		}
		return s.readChat(p, t, q.Limit)
	case "stop":
		if err := s.hold(p, "user"); err != nil {
			return rpc.Response{Error: "没能全部停下，请用户到项目里查看"}
		}
		return rpc.Response{Text: "项目「" + p.Name + "」已全部停止，要由用户点继续。"}
	}
	if home.Held != "" {
		return rpc.Response{Error: "助手已停止，请用户点继续后再转交"}
	}
	if err := s.tell(p, q); err != nil {
		return rpc.Response{Error: explain(err, p, "")}
	}
	s.live.bump()
	s.live.poke()
	return told(p)
}

func told(p projects.Project) rpc.Response {
	return rpc.Response{Text: "已转交给项目「" + p.Name + "」的主对话，做完会自动回报，不用等。"}
}

func canTell(p projects.Project) error {
	switch {
	case p.Archived:
		return errors.New("项目已归档，请用户先恢复项目")
	case p.Held != "":
		return errors.New("项目已停止，请用户在项目里点继续后再转交")
	case p.NextID != "":
		return errors.New("正在切换主对话，请等切换完成再转交")
	}
	return nil
}

// A tell always goes through the durable queue, even for an idle terminal.
// Its request ID identifies both the Ask and the corresponding message.
func (s *Server) tell(p projects.Project, q rpc.Request) error {
	if strings.TrimSpace(q.Text) == "" || strings.ContainsAny(q.Text, "\x00\x1b") {
		return errors.New("请写清要转交的话，不要带终端控制符")
	}
	if q.RequestID == "" {
		q.RequestID = rand.Text()
	}
	if p.PrimaryID == "" {
		// Two simultaneous first requests must share one main chat.
		lock := s.live.thread(p.ID)
		lock.Lock()
		defer lock.Unlock()
		p = s.project(p.ID)
	}
	if p.Ask(q.RequestID) != nil {
		return nil
	}
	if err := canTell(p); err != nil {
		return err
	}
	t, ok := p.Thread(p.PrimaryID)
	if !ok {
		if q.Agent == "" {
			q.Agent = "claude"
		}
		var err error
		t, err = s.launch(p, projects.NewThread{Thread: projects.Thread{
			Agent: q.Agent, Model: q.Model, Effort: q.Effort, Request: q.RequestID,
		}}, mainChat)
		if err != nil {
			return err
		}
	} else if t.Request != q.RequestID && (q.Agent != "" || q.Model != "" || q.Effort != "") {
		return errors.New("已有主对话，请去掉 --agent、--model 和 --effort 再转交")
	}

	lock := s.live.thread(t.ID)
	lock.Lock()
	defer lock.Unlock()
	p = s.project(p.ID)
	if p.Ask(q.RequestID) != nil {
		return nil
	}
	if t.ID != p.PrimaryID {
		return errors.New("主对话已变更，请查过状态再转交")
	}
	t, _ = p.Thread(t.ID)
	switch s.view(t.ID).State {
	case "needs_you":
		return errors.New("主对话正在等用户选择或登录，请用户处理后再转交")
	case "ended":
		return errors.New("主对话已退出，请用户先恢复主对话")
	}
	if t.Pane == "" {
		return errors.New("主对话没有启动，请用户先恢复主对话")
	}
	a := projects.Ask{ID: q.RequestID, At: time.Now().UnixMilli(), Text: q.Text}
	text, brief := s.attach(p, t, relayText(a))
	return s.store.Change(p.ID, func(p *projects.Project) error {
		if p.Ask(a.ID) != nil {
			return nil
		}
		if err := canTell(*p); err != nil {
			return err
		}
		if p.PrimaryID != t.ID {
			return errors.New("主对话已变更，请查过状态再转交")
		}
		p.AddAsk(a)
		briefed(p, t.ID, brief)
		return p.ChangeThread(t.ID, func(t *projects.Thread) {
			t.Queue = append(t.Queue, projects.Outgoing{ID: a.ID, Text: text, State: "queued"})
		})
	})
}
