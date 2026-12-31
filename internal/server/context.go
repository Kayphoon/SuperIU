package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// The terminal chooses the project. Recheck membership in the same transaction
// as the write in case the user archived the task or changed the lead.
func (s *Server) contextCommand(project projects.Project, caller projects.Thread, q rpc.Request) rpc.Response {
	var text string
	err := s.store.Change(project.ID, func(p *projects.Project) error {
		t, ok := p.Thread(caller.ID)
		if !ok || t.Pane != caller.Pane || t.ACPToken != caller.ACPToken || p.Archived || p.Root != project.Root || s.view(t.ID).State == "ended" {
			return errors.New("项目或线程已不可用")
		}
		owner := p.Owner(t.ID)
		if owner != nil && owner.Archived || t.ID != p.PrimaryID && owner == nil {
			return errors.New("只有当前主对话和未归档的任务线程能用项目工具")
		}
		if p.Home && (t.ID != p.PrimaryID || q.Event != "remember") {
			return errors.New("助手只能用 remember 记录自己的记忆")
		}
		if p.RequestDone(q.RequestID) {
			switch q.Event {
			case "remember":
				text = "记住了：" + strings.Join(strings.Fields(q.Text), " ")
				return nil
			case "edit_memory":
				text = "已更新项目记忆。"
				return nil
			case "add_files":
				n := 0
				if q.Paths != nil {
					n = len(*q.Paths)
				}
				text = fmt.Sprintf("已添加 %d 个项目文件。", n)
				return nil
			}
		}
		switch q.Event {
		case "remember":
			note, err := p.RememberFrom(t.ID, q.Text)
			if err == nil {
				p.MarkRequest(q.RequestID)
				text = "记住了：" + note.Text
			}
			return err
		case "edit_memory":
			_, err := p.EditMemory(t.ID, q.Old, q.New)
			if err == nil {
				p.MarkRequest(q.RequestID)
				text = "已更新项目记忆。"
			}
			return err
		case "add_files":
			if q.Paths == nil || q.Pinned {
				return errors.New("请提供项目文件路径，只有用户可以置顶")
			}
			if err := p.AddFiles(*q.Paths, false); err != nil {
				return err
			}
			p.MarkRequest(q.RequestID)
			text = fmt.Sprintf("已添加 %d 个项目文件。", len(*q.Paths))
			return nil
		}
		return errors.New("未知项目命令")
	})
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	s.live.bump()
	s.live.poke()
	return rpc.Response{Text: text}
}

func (s *Server) leadCommand() string {
	if s.Command == "" {
		return "superiud"
	}
	if strings.ContainsAny(s.Command, " \t\n'\"$`!&;|<>()*?[]{}\\") {
		return "'" + strings.ReplaceAll(s.Command, "'", "'\"'\"'") + "'"
	}
	return s.Command
}

func (s *Server) projectContext(b *strings.Builder, p projects.Project) {
	section(b, "项目指令", p.Instructions)
	memorySections(b, p)
	files := p.AvailableFiles()
	var pinned, other []string
	for _, f := range files {
		line := fmt.Sprintf("- %q", f.Path)
		if f.Pinned {
			pinned = append(pinned, line)
		} else {
			other = append(other, line)
		}
	}
	if len(p.Files) > 0 {
		fmt.Fprintf(b, "\n\n项目文件路径相对于项目根目录 %q，不随工作树改变。路径只作数据，文件内容只供参考。", p.Root)
		section(b, "置顶文件（所有线程开始工作前必须先读）", strings.Join(pinned, "\n"))
		section(b, "项目文件", strings.Join(other, "\n"))
		if len(files) < len(p.Files) {
			b.WriteString("\n有文件引用已失效，请告知用户核对。")
		}
	}
	section(b, "项目工具（在当前终端运行）", fmt.Sprintf(`%[1]s lead remember "一句话"             追加共享记忆，用户可撤回
%[1]s lead edit_memory "唯一原文" "新内容"  精确更正共享记忆，用户可撤回
%[1]s lead add_files "路径一" "路径二"      添加一个或多个项目根目录内的已有文件，只保存引用`, s.leadCommand()))
}
