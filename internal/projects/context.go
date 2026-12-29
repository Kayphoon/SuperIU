package projects

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// contextPath is lexical so stale references can still be removed. Never
// interpret a path relative to the daemon's cwd or a worker's worktree.
func (p *Project) contextPath(path string) (string, error) {
	if p.Home || p.Archived || !filepath.IsAbs(p.Root) || filepath.Clean(p.Root) != p.Root {
		return "", errors.New("项目目录不可用")
	}
	// Rel and Clean would turn a directory lookup like f/. into a file.
	_, leaf := filepath.Split(path)
	if leaf == "" || leaf == "." || strings.TrimSpace(path) == "" || !utf8.ValidString(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return "", errors.New("请输入有效的文件路径")
	}
	for part := range strings.SplitSeq(path, string(filepath.Separator)) {
		if part == ".." {
			return "", errors.New("文件路径不能含有上级目录")
		}
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(p.Root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return "", errors.New("文件必须位于项目目录内")
		}
		path = rel
	}
	return filepath.Clean(path), nil
}

// Create stores the resolved root. Reject a later symlink substitution at
// the root or any descendant. Only inspect metadata, never copy file data.
func (p *Project) checkFile(path string) error {
	resolved, err := filepath.EvalSymlinks(p.Root)
	if err != nil || resolved != p.Root {
		return errors.New("项目目录已移动或变成符号链接")
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return errors.New("项目目录不可用")
	}
	defer root.Close()
	var prefix string
	for part := range strings.SplitSeq(path, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || prefix == path && !info.Mode().IsRegular() {
			return errors.New("请使用项目内已存在的普通文件，不支持目录或符号链接")
		}
	}
	return nil
}

// AvailableFiles rechecks saved references before including them in a brief.
func (p *Project) AvailableFiles() []ContextFile {
	var files []ContextFile
	for _, f := range p.Files {
		if path, err := p.contextPath(f.Path); err == nil && path == f.Path && p.checkFile(path) == nil {
			files = append(files, f)
		}
	}
	return files
}

func (p *Project) AddFiles(paths []string, pinned bool) error {
	if len(paths) == 0 {
		return errors.New("请至少提供一个文件")
	}
	seen := make(map[string]bool, len(p.Files))
	for _, f := range p.Files {
		seen[f.Path] = true
	}
	var batch []ContextFile
	for _, input := range paths {
		path, err := p.contextPath(input)
		if err != nil {
			return err
		}
		if seen[path] {
			return errors.New("文件已添加或本次选择有重复")
		}
		if err := p.checkFile(path); err != nil {
			return err
		}
		seen[path] = true
		batch = append(batch, ContextFile{Path: path, Pinned: pinned})
	}
	p.Files = append(p.Files, batch...)
	return nil
}

func (p *Project) fileIndex(input string) (int, error) {
	path, err := p.contextPath(input)
	if err != nil {
		return -1, err
	}
	i := slices.IndexFunc(p.Files, func(f ContextFile) bool { return f.Path == path })
	if i < 0 {
		return -1, errors.New("项目中没有这条文件引用")
	}
	return i, nil
}

func (p *Project) PinFile(input string, pinned bool) error {
	i, err := p.fileIndex(input)
	if err != nil {
		return err
	}
	if pinned {
		if err := p.checkFile(p.Files[i].Path); err != nil {
			return err
		}
	}
	p.Files[i].Pinned = pinned
	return nil
}

func (p *Project) RemoveFile(input string) error {
	i, err := p.fileIndex(input)
	if err != nil {
		return err
	}
	p.Files = slices.Delete(p.Files, i, i+1)
	return nil
}
