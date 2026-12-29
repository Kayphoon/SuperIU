package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const leadWaitReason = "主对话禁止阻塞等待（sleep、hc wait、superiud lead wait 或循环轮询）。只剩等待时，请立刻结束当前轮，不要重试。用户可以继续打字，线程有结果时会自动回报并唤醒主对话。"

const leadUsage = `用法（在 SuperIU 会话终端里用）：
项目主对话
  superiud lead start --agent codex|agy|agy-acp|claude|pi [--model M] [--effort low|medium|high|xhigh|max] [--read-only] "标题" "说明"
  superiud lead start ... "标题" --file -      说明从标准输入读
  superiud lead send 编号 "话"                 长的话用 --file -
  superiud lead status
  superiud lead read 编号|main [--limit 20]
  superiud lead stop 编号

项目主对话和任务线程
  superiud lead remember "一句话"
  superiud lead edit_memory "唯一原文" "替换内容"
  superiud lead add_files "相对项目根的路径" [更多路径...]

SuperIU 助手
  superiud lead projects
  superiud lead status ["项目名"]
  superiud lead tell "项目名" "话"              长的话用 --file -
  superiud lead tell "项目名" --file - [--agent A] [--model M] [--effort E]
  superiud lead read "项目名" [--limit 20]
  superiud lead read "项目名#3" [--limit 20]
  superiud lead stop "项目名"                   全部停止，由用户点继续
  superiud lead remember "一句话"
tell 只在新建主对话时可指定 agent、model 和 effort，默认用 claude。`

// parseLead turns a command line into a request. Anything unknown is an error,
// because a typo must not start work with other settings.
func parseLead(args []string, stdin io.Reader) (rpc.Request, error) {
	usage := func(why string) (rpc.Request, error) { return rpc.Request{}, errors.New(why + "\n" + leadUsage) }
	if len(args) == 0 {
		return usage("缺少命令")
	}
	// Reject locally, before reading stdin, contacting the daemon or retrying.
	if args[0] == "wait" {
		return rpc.Request{}, errors.New(leadWaitReason)
	}
	q := rpc.Request{Op: "lead", Event: args[0]}
	allowed := map[string]string{
		"start": "--agent --model --effort --read-only --file", "send": "--file", "status": "", "read": "--limit", "stop": "", "remember": "",
		"edit_memory": "", "add_files": "",
		"projects": "", "tell": "--agent --model --effort --file",
	}
	flags, ok := allowed[q.Event]
	if !ok {
		return usage("没有命令 " + q.Event)
	}
	var words []string
	fromFile := false
	for i := 1; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if !strings.HasPrefix(name, "--") {
			words = append(words, args[i])
			continue
		}
		if name == "--" {
			words = append(words, args[i+1:]...)
			break
		}
		if !strings.Contains(" "+flags+" ", " "+name+" ") {
			return usage("lead " + q.Event + " 没有参数 " + name)
		}
		if name == "--read-only" {
			q.ReadOnly = true
			continue
		}
		if !inline {
			if i++; i >= len(args) {
				return usage(name + " 后面缺内容")
			}
			value = args[i]
		}
		if strings.TrimSpace(value) == "" {
			return usage(name + " 后面缺内容")
		}
		switch name {
		case "--agent":
			q.Agent = value
		case "--model":
			q.Model = value
		case "--effort":
			q.Effort = value
		case "--limit":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return usage("--limit 要是正整数")
			}
			q.Limit = n
		case "--file":
			if value != "-" {
				return usage("--file 只支持 -，也就是标准输入")
			}
			b, err := io.ReadAll(io.LimitReader(stdin, 1<<20+1))
			if err != nil {
				return q, err
			}
			if len(b) > 1<<20 {
				return usage("说明太长")
			}
			// A here-document contributes the newline before its end mark.
			// Keep indentation and any blank lines that belong to the task.
			q.Text, fromFile = strings.TrimSuffix(string(b), "\n"), true
		}
	}
	switch q.Event {
	case "edit_memory":
		if len(words) != 2 || strings.TrimSpace(words[0]) == "" || strings.TrimSpace(words[1]) == "" {
			return usage("edit_memory 需要原文和替换内容")
		}
		q.Old, q.New = words[0], words[1]
		return q, nil
	case "add_files":
		if len(words) == 0 {
			return usage("add_files 需要至少一个路径")
		}
		for _, path := range words {
			if strings.TrimSpace(path) == "" {
				return usage("文件路径不能为空")
			}
		}
		q.Paths = &words
		return q, nil
	}
	need := map[string]int{"start": 2, "send": 2, "status": 0, "read": 1, "stop": 1, "remember": 1, "projects": 0, "tell": 2}[q.Event]
	if q.Event == "status" && len(words) > 0 {
		need = 1
	}
	if fromFile {
		need--
	}
	if len(words) != need {
		return usage(fmt.Sprintf("lead %s 要 %d 个参数，收到 %d 个。有空格的内容要加引号", q.Event, need, len(words)))
	}
	switch q.Event {
	case "start":
		q.Title = words[0]
		if q.Agent == "" {
			return usage("缺少 --agent")
		}
	case "status":
		if len(words) == 0 {
			return q, nil
		}
		fallthrough
	case "send", "read", "stop", "tell":
		q.Item = words[0]
		if strings.TrimSpace(q.Item) == "" {
			return usage("缺少项目名或线程编号")
		}
	}
	if q.Event == "remember" || need == 2 {
		q.Text = words[len(words)-1]
	}
	if q.Event == "tell" && strings.TrimSpace(q.Text) == "" {
		return usage("缺少要转交的话")
	}
	return q, nil
}

func lead(dir string, args []string, stdin io.Reader, out io.Writer) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, leadUsage)
		return nil
	}
	q, err := parseLead(args, stdin)
	if err != nil {
		return err
	}
	q.Terminal, q.RequestID = os.Getenv("SUPERIU_ACP_TOKEN"), rand.Text()
	if q.Terminal == "" {
		q.Terminal = os.Getenv("HC_TERMINAL_ID")
	}
	if q.Terminal == "" {
		return errors.New("只能在 SuperIU 会话的终端里用")
	}
	var res rpc.Response
	if err = post(dir, q, &res, 2*time.Minute); err != nil {
		// superiud answers the same request with what it did the first time.
		time.Sleep(2 * time.Second)
		q.Retry = true
		if err = post(dir, q, &res, 2*time.Minute); err != nil {
			return errors.New("连不上 superiud，不确定有没有执行，先用 lead status 看看")
		}
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	_, err = fmt.Fprintln(out, res.Text)
	return err
}
