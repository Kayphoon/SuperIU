package server

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	maxReadFileSize = 256 << 10
	binarySniffSize = 8 << 10
)

func (s *Server) readFile(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
	}
	if strings.TrimSpace(q.Path) == "" {
		return rpc.Response{Error: "文件路径不能为空"}
	}
	state := s.store.Snapshot()
	p, ok := findProject(state, q.Project)
	if !ok {
		return rpc.Response{Error: "unknown project"}
	}
	base := p.Root
	if q.Thread != "" {
		t, ok := p.Thread(q.Thread)
		if !ok {
			return rpc.Response{Error: "unknown thread in project"}
		}
		base = folder(p, t)
	}
	res, err := readProjectFile(base, q.Path)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	return rpc.Response{ReadFileResult: &res}
}

func withinPath(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func readProjectFile(base, requested string) (rpc.ReadFileResult, error) {
	var out rpc.ReadFileResult
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return out, err
	}
	baseReal, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return out, errors.New("项目目录不可用")
	}
	var candidate string
	if filepath.IsAbs(requested) {
		candidate, err = filepath.Abs(requested)
	} else {
		candidate, err = filepath.Abs(filepath.Join(baseAbs, requested))
	}
	if err != nil {
		return out, err
	}
	if filepath.IsAbs(requested) {
		if !withinPath(baseAbs, candidate) && !withinPath(baseReal, candidate) {
			return out, errors.New("文件路径超出项目目录")
		}
	} else if !withinPath(baseAbs, candidate) {
		return out, errors.New("文件路径超出项目目录")
	}
	target, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, errors.New("文件不存在")
		}
		return out, err
	}
	if !withinPath(baseReal, target) {
		return out, errors.New("文件路径超出项目目录")
	}
	info, err := os.Stat(target)
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() {
		return out, errors.New("只能读取普通文件")
	}
	rel, err := filepath.Rel(baseReal, target)
	if err != nil {
		return out, err
	}
	out.FilePath = filepath.ToSlash(rel)

	f, err := os.Open(target)
	if err != nil {
		return out, err
	}
	defer f.Close()
	buf := make([]byte, maxReadFileSize+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return out, err
	}
	data := buf[:n]
	if bytes.IndexByte(data[:min(len(data), binarySniffSize)], 0) >= 0 {
		out.Binary = true
		return out, nil
	}
	if n > maxReadFileSize {
		out.Truncated = true
		data = data[:maxReadFileSize]
	}
	out.Content = string(data)
	out.TotalLines = countLines(out.Content)
	return out, nil
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}
