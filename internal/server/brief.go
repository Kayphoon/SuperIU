package server

import (
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
)

const (
	briefHead  = "[SuperIU 说明 "
	relayHead  = "[SuperIU 转交 "
	reportHead = "[SuperIU 回报 "
	omitted    = "…（后面省略）"
)

var agentNames = map[string]string{"claude": "Claude Code", "agy": "agy", "agy-acp": "agy (ACP)", "codex": "Codex", "pi": "Pi"}

var stateWords = map[string]string{
	"starting": "正在启动", "working": "正在做", "needs_you": "等用户决定", "done": "有结果",
	"idle": "空闲", "error": "出错停了", "ended": "已退出", "unknown": "看不出状态",
}

func shorten(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n]) + omitted
	}
	return strings.TrimSpace(s)
}

func section(b *strings.Builder, title, body string) {
	if body = strings.TrimSpace(body); body != "" {
		fmt.Fprintf(b, "\n\n## %s\n%s", title, body)
	}
}

func engine(t projects.Thread) string {
	parts := []string{agentNames[t.Agent]}
	for _, s := range []string{t.Model, t.Effort} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

func folder(p projects.Project, t projects.Thread) string {
	if t.Dir != "" {
		return t.Dir
	}
	return p.Root
}

func shellWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (s *Server) shellCommand() string {
	if s.Command == "" {
		return "superiud"
	}
	return shellWord(s.Command)
}

func memorySections(b *strings.Builder, p projects.Project) {
	section(b, "项目记忆", p.Memory)
	section(b, "整理出的记忆（后台模型自动归纳，和项目记忆冲突时以项目记忆为准）", p.Digest)
}

// workerBrief goes below the words of the task, once.
func (s *Server) workerBrief(p projects.Project, f *projects.Feature, t projects.Thread) (id, text string) {
	id = rand.Text()[:10]
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s]\n以下由 SuperIU 自动附上。你在项目「%s」里负责这一件事", briefHead, id, p.Name)
	if f != nil {
		fmt.Fprintf(&b, "：%s（#%d）", f.Title, t.N)
	}
	b.WriteString("。")
	switch {
	case t.ReadOnly:
		b.WriteString("\n只查不改：不要修改、新建或删除项目里的文件，也不要提交。")
	case t.Branch != "":
		fmt.Fprintf(&b, "\n当前目录是单独的 worktree，分支 %s。这里没有装依赖，也没有别处未提交的改动。只在这个目录里改，改完提交到这个分支，不要合并，也不要推送，除非任务里要求。", t.Branch)
	}
	command := s.shellCommand()
	// hc does not necessarily inherit the daemon's data directory.
	if s.Dir != "" {
		command = "SUPERIU_HOME=" + shellWord(s.Dir) + " " + command
	}
	section(&b, "同步进度", fmt.Sprintf(`在自己的终端运行以下命令，把示例换成本轮的真实步骤。开始时列清单，进度变化时更新一句话和累计完成数。
%[1]s note --line '正在验证' --step '检查需求' --step '验证结果' --done 1
%[1]s note --done 2
单独用 --line 可更新一句话。--step 会替换整份清单，未带 --done 时从 0 开始。新一轮重新列步骤。最多 32 步，每项和进度行限单行 200 字。不要写入密钥。`, command))
	s.projectContext(&b, p)
	if t.Agent != "agy" {
		b.WriteString("\n\n如需查看最新的项目记忆，可随时调用 MCP 工具 `memory_read`。")
	}
	b.WriteString("\n\n## 做完时\n")
	b.WriteString("- 任务里要求的都做到，并跑过这里能跑的验证，才算做完。\n")
	b.WriteString("- 最后一条回复就是报告：改了什么，验证了什么、结果如何，哪些没验证。\n")
	b.WriteString("- 有要用户定的事，写出选项、各自的结果和你的建议，然后停下来等，不要替用户决定。")
	return id, b.String()
}

// leadBrief tells a session how to direct others and, on a switch, what
// happened before it took over.
func (s *Server) leadBrief(p projects.Project) (id, text string) {
	id = rand.Text()[:10]
	command := s.leadCommand()
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s]\n以下由 SuperIU 自动附上。你是项目「%s」的主对话，只负责指挥：听用户说目标，拆成任务，派给线程，收结果，告诉用户。不要自己改文件、跑构建或派子代理，活都由线程去干。", briefHead, id, p.Name)
	b.WriteString("\n以 [SuperIU 转交 开头的消息是 SuperIU 助手替用户交给你的目标，做完后最后一条回复会自动送回助手。")
	section(&b, "派工命令（在终端里运行）", fmt.Sprintf(`%[1]s lead start --agent codex --model M --effort high "标题" --file - <<'EOF'
写清目标、范围、完成标准和怎么验证。线程看不到这段对话，它需要知道的都写进来。
EOF
%[1]s lead start --read-only ...   只查不改，用项目目录。不加这个参数时，每条线程有自己的 worktree 和分支
%[1]s lead send 3 "补充或退回的话"   长的话用 --file - 从标准输入读
%[1]s lead status                  所有线程的状态
%[1]s lead read 3 --limit 20       看线程的原对话。read main 看你接手之前的主对话
%[1]s lead stop 3                  停下这一轮
%[1]s lead remember "一句话"        记进项目记忆，用户能撤回`, command))
	section(&b, "派给谁", p.Rules())
	section(&b, "规矩", `- 不用先问能不能派，直接派。互不相干的活同时派，数量不限。
- 派完就结束这一轮，让用户随时能继续对话。禁止阻塞等待线程、sleep 或轮询状态。线程停下后 SuperIU 会自动回报。
- 回报里没写验证结果的，先退回去让它补，再告诉用户。
- 线程在等用户决定时，用户自己会在它的任务页回答，你不要代答。
- 任务算不算完成由用户点，你不能标。
- 用户说了以后都要遵守的规矩或决定，用 remember 记一句。`)
	s.projectContext(&b, p)
	if lt, ok := p.Thread(p.PrimaryID); !ok || lt.Agent != "agy" {
		section(&b, "记忆 MCP 工具", fmt.Sprintf(`- memory_read：随时读取最新的项目记忆
- memory_add：新增一条项目记忆
- memory_edit：修改或整理项目记忆
（也可继续使用 %s lead remember "一句话"）`, command))
	}
	section(&b, "现在的线程", s.board(p, false))
	if n := len(p.Leads); n > 1 {
		if old, ok := p.Thread(p.Leads[n-2].Thread); ok && old.ID != p.PrimaryID {
			section(&b, "你接手之前最近的对话", s.lastWords(p, old, 8, 1500))
		}
	}
	return id, b.String()
}

// board lists the threads the way superiud lead status prints them.
func (s *Server) board(p projects.Project, all bool) string {
	var lines []string
	for _, f := range p.Features {
		if f.Archived || f.Status == "done" && !all {
			continue
		}
		stage := map[string]string{"todo": "待开始", "doing": "进行中", "review": "待验收", "done": "已完成"}[f.Status]
		if len(f.Threads) == 0 {
			lines = append(lines, fmt.Sprintf("（没有线程） %s：%s", stage, f.Title))
		}
		for _, t := range f.Threads {
			v := withProgress(s.view(t.ID), t)
			state := stateWords[v.State]
			if state == "" {
				state = "看不出状态"
			}
			if v.Step != "" {
				state += "，" + shorten(v.Step, 60)
			}
			if v.Ask != nil && v.Ask.Question != "" {
				state += "：" + shorten(v.Ask.Question, 120)
			}
			lines = append(lines, fmt.Sprintf("#%d %s：%s（%s，%s）", t.N, stage, f.Title, engine(t), state))
		}
	}
	return strings.Join(lines, "\n")
}

// lastWords quotes the end of a conversation without tool calls.
func (s *Server) lastWords(p projects.Project, t projects.Thread, count, each int) string {
	page, err := s.run.Messages(folder(p, t), t.Agent, t.Pane, t.Record, "")
	if err != nil {
		return ""
	}
	var lines []string
	for _, m := range fold(p, t, page.Messages) {
		who := ""
		switch {
		case m.Role == "user" && m.Kind == "":
			who = "用户"
		case m.Role == "user" && m.Kind == "report":
			who = "线程回报"
			if p.Home {
				who = "项目回报"
			}
		case m.Role == "user" && m.Kind == "relay":
			who = "SuperIU 助手"
		case m.Role == "assistant":
			who = "回复"
		default:
			continue
		}
		lines = append(lines, who+"："+shorten(m.Text, each))
	}
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n\n")
}

func relayText(a projects.Ask) string {
	return relayHead + a.ID + "]\nSuperIU 助手替用户转来的，当作用户交给你的目标来做。都做完后你的最后一条回复会自动送回给它。\n\n" + a.Text
}

// relayBody removes the daemon's introduction only for a known transfer.
func relayBody(p *projects.Project, text string) (id, body string) {
	rest, ok := strings.CutPrefix(text, relayHead)
	if !ok {
		return "", text
	}
	id, rest, ok = strings.Cut(rest, "]")
	if !ok || id == "" || p.Ask(id) == nil {
		return "", text
	}
	_, body, ok = strings.Cut(rest, "\n\n")
	if !ok {
		return "", text
	}
	return id, body
}

// fold marks the texts that superiud itself typed. Only IDs that it gave out
// count, so other text that looks the same stays an ordinary message.
func fold(p projects.Project, t projects.Thread, in []harness.Message) []harness.Message {
	out := make([]harness.Message, 0, len(in))
	for _, m := range in {
		if m.Role != "user" {
			out = append(out, m)
			continue
		}
		if rest, ok := strings.CutPrefix(m.Text, reportHead); ok {
			id, _, _ := strings.Cut(rest, "]")
			for _, r := range p.Reports {
				if r.ID == id && r.Sent {
					m.Kind, m.Title = "report", reportTitle(r)
				}
			}
		}
		if id, body := relayBody(&p, m.Text); id != "" {
			m.Kind, m.Title, m.Text = "relay", "SuperIU 助手", body
		}
		at := briefAt(t, m.Text)
		if at < 0 {
			out = append(out, m)
			continue
		}
		brief := m
		brief.ID, brief.Kind, brief.Title, brief.Text = m.ID+":brief", "brief", "", m.Text[at:]
		if m.Text = strings.TrimSpace(m.Text[:at]); m.Text != "" {
			out = append(out, m)
		}
		out = append(out, brief)
	}
	return out
}

func briefAt(t projects.Thread, text string) int {
	for _, id := range t.Briefs {
		if i := strings.Index(text, briefHead+id+"]"); i >= 0 {
			return i
		}
	}
	return -1
}

// unbrief is the part of a waiting message that someone wrote.
func unbrief(t projects.Thread, text string) string {
	if i := briefAt(t, text); i >= 0 {
		return strings.TrimSpace(text[:i])
	}
	return text
}

func reportTitle(r projects.Report) string {
	var parts []string
	for _, i := range r.Items {
		if i.N == 0 {
			parts = append(parts, i.Title)
		} else {
			parts = append(parts, fmt.Sprintf("#%d %s", i.N, i.Title))
		}
	}
	return strings.Join(parts, "、")
}

func reportText(r projects.Report) string {
	var b strings.Builder
	if len(r.Items) > 0 && r.Items[0].N == 0 {
		fmt.Fprintf(&b, "%s%s]\n这是 SuperIU 自动送回的项目回报，不是用户说的话。", reportHead, r.ID)
	} else {
		fmt.Fprintf(&b, "%s%s]\n%d 条线程停下了。这是 SuperIU 发的，不是用户说的话。", reportHead, r.ID, len(r.Items))
	}
	for _, i := range r.Items {
		if i.N == 0 {
			status := "做完了"
			if i.State == "ended" || i.State == "error" {
				status = stateWords[i.State]
			}
			fmt.Fprintf(&b, "\n\n## 项目「%s」%s\n用 lead read %q 看原对话。", i.Title, status, i.Title)
			if i.Text != "" {
				b.WriteString("\n主对话的最后一条回复：\n" + shorten(i.Text, 4000))
			}
			continue
		}
		fmt.Fprintf(&b, "\n\n## #%d %s：%s", i.N, i.Title, stateWords[i.State])
		if len(i.Said) > 0 {
			b.WriteString("\n用户在这条线程里直接说过：")
			for _, s := range i.Said {
				b.WriteString("\n- " + strings.ReplaceAll(shorten(s, 500), "\n", " "))
			}
		}
		if i.Text == "" {
			b.WriteString("\n没有读到它的回复，用 lead read 看原对话。")
		} else {
			b.WriteString("\n它的最后一条回复：\n" + shorten(i.Text, 4000))
		}
	}
	return b.String()
}

// attach adds what a thread has to know to the first message it gets, and
// names the text so that briefed can record it.
func (s *Server) attach(p projects.Project, t projects.Thread, text string) (string, string) {
	lead := p.Lead()
	switch {
	case lead != nil && t.ID == lead.Thread:
		if lead.Briefed {
			return text, ""
		}
		compose := s.leadBrief
		if p.Home {
			compose = s.homeBrief
		}
		id, brief := compose(p)
		return text + "\n\n" + brief, id
	case t.ID == p.NextID:
		return text, ""
	}
	if len(t.Briefs) > 0 {
		return text, ""
	}
	id, brief := s.workerBrief(p, p.Owner(t.ID), t)
	return text + "\n\n" + brief, id
}

func briefed(p *projects.Project, thread, id string) {
	if id == "" {
		return
	}
	if l := p.Lead(); l != nil && l.Thread == thread {
		l.Briefed = true
	}
	p.EachThread(func(t *projects.Thread) {
		if t.ID == thread {
			t.Briefs = append(t.Briefs, id)
		}
	})
}
