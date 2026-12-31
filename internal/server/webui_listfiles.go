package server

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

const (
	defaultListMaxEntries = 500
	maxListMaxEntries     = 2000
)

func (s *Server) listProjectFiles(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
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
	sub := q.SubPath
	if strings.TrimSpace(sub) == "" {
		sub = q.Path
	}
	maxEntries := q.MaxEntries
	if maxEntries <= 0 {
		maxEntries = defaultListMaxEntries
	}
	if maxEntries > maxListMaxEntries {
		maxEntries = maxListMaxEntries
	}
	res, err := listProjectDir(base, sub, maxEntries)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	return rpc.Response{ListProjectFilesResult: &res}
}

func listProjectDir(base, requested string, maxEntries int) (rpc.ListProjectFilesResult, error) {
	out := rpc.ListProjectFilesResult{Files: []rpc.ProjectFileEntry{}}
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
			return out, errors.New("目录不存在")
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
	if !info.IsDir() {
		return out, errors.New("只能列出目录")
	}
	relDir, err := filepath.Rel(baseReal, target)
	if err != nil {
		return out, err
	}
	if relDir == "." {
		relDir = ""
	}
	allowHidden := strings.HasPrefix(filepath.Base(target), ".") && filepath.Base(target) != "." && filepath.Base(target) != ".."

	entries, err := os.ReadDir(target)
	if err != nil {
		return out, err
	}
	all := make([]rpc.ProjectFileEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == ".DS_Store" || name == "node_modules" {
			continue
		}
		if !allowHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(target, name)
		realPath, err := filepath.EvalSymlinks(full)
		if err != nil || !withinPath(baseReal, realPath) {
			continue
		}
		info, err := os.Stat(realPath)
		if err != nil {
			continue
		}
		rel := name
		if relDir != "" {
			rel = filepath.Join(relDir, name)
		}
		switch {
		case info.IsDir():
			all = append(all, rpc.ProjectFileEntry{Path: filepath.ToSlash(rel), Name: name, Type: "dir"})
		case info.Mode().IsRegular():
			all = append(all, rpc.ProjectFileEntry{Path: filepath.ToSlash(rel), Name: name, Type: "file", Size: info.Size()})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Type != all[j].Type {
			return all[i].Type == "dir"
		}
		return all[i].Name < all[j].Name
	})
	if len(all) > maxEntries {
		all = all[:maxEntries]
		out.Truncated = true
	}
	out.Files = all
	return out, nil
}
