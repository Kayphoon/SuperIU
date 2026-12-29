package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const noteUsage = `用法（仅限任务线程）
  superiud note --line '正在验证' --step '实现' --step '验证' --done 1
  superiud note --done 2
省略的字段保留。--step 替换整份清单，默认从 0 开始。--done 是累计完成数。`

func parseNote(args []string) (*rpc.Note, error) {
	n := new(rpc.Note)
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if !inline {
			i++
			if i == len(args) || strings.HasPrefix(args[i], "--") {
				return nil, errors.New(noteUsage)
			}
			value = args[i]
		}
		switch name {
		case "--line":
			if n.Line != nil {
				return nil, errors.New("只能提供一个 --line")
			}
			n.Line = &value
		case "--step":
			n.Steps = append(n.Steps, value)
		case "--done":
			count, err := strconv.ParseUint(value, 10, 16)
			if err != nil || n.Done != nil {
				return nil, errors.New("--done 只能提供一个非负整数")
			}
			n.Done = new(int(count))
		default:
			return nil, errors.New(noteUsage)
		}
	}
	return n, n.Validate()
}

func note(dir string, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, noteUsage)
		return err
	}
	n, err := parseNote(args)
	if err != nil {
		return err
	}
	terminal := os.Getenv("HC_TERMINAL_ID")
	if terminal == "" {
		return errors.New("请在 SuperIU 任务线程自己的终端里运行 note")
	}
	var res rpc.Response
	if err := post(dir, rpc.Request{Op: "note", Terminal: terminal, Note: n}, &res, 5*time.Second); err != nil {
		return fmt.Errorf("无法确认进度是否已更新: %w", err)
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	_, err = fmt.Fprintln(out, res.Text)
	return err
}
