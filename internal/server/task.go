package server

import (
	"errors"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/worktree"
)

const maxOutputs = 40

var (
	pullRequest = regexp.MustCompile(`https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[0-9]+`)
	namedFile   = regexp.MustCompile("`([^`\\s:]+\\.[A-Za-z0-9]{1,8})(?::[0-9]+)?`|\\]\\(([^)\\s:]+\\.[A-Za-z0-9]{1,8})\\)")
	sentenceEnd = regexp.MustCompile(`[。！？!?]|\.(?:\s|$)|\n`)
)

// summary is the first two sentences, without Markdown marks at the start.
func summary(text string) string {
	text = strings.TrimSpace(text)
	var kept string
	for range 2 {
		text = strings.TrimLeft(text, "#*->· \t\n")
		at := sentenceEnd.FindStringIndex(text)
		if at == nil {
			kept += " " + text
			break
		}
		kept += " " + text[:at[1]]
		text = text[at[1]:]
	}
	return shorten(strings.NewReplacer("**", "", "`", "").Replace(strings.TrimSpace(kept)), 160)
}

func kindOf(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return "doc"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	case ".pdf", ".zip", ".gz", ".mp4", ".mov", ".ico", ".woff2", ".xlsx", ".docx":
		return "binary"
	}
	return "code"
}

// task collects what a task's page shows: a summary, and what its threads made
// in their own folders.
func (s *Server) task(p projects.Project, q rpc.Request) rpc.Response {
	i := slices.IndexFunc(p.Features, func(f projects.Feature) bool { return f.ID == q.Feature })
	if i < 0 {
		return rpc.Response{Error: "unknown feature in project"}
	}
	f := p.Features[i]
	out := rpc.Task{Summary: summary(f.Notes)}
	seen := map[string]bool{}
	for _, t := range slices.Backward(f.Threads) {
		var reply string
		if t.StoppedAt == 0 {
			reply = s.view(t.ID).Reply
			if page, err := s.run.Messages(folder(p, t), t.Agent, t.Pane, t.Record, ""); err == nil {
				for _, m := range slices.Backward(page.Messages) {
					if m.Role == "assistant" {
						reply = m.Text
						break
					}
				}
			}
		}
		if reply != "" && len(seen) == 0 && !seen["summary"] {
			out.Summary, seen["summary"] = summary(reply), true
		}
		for _, link := range pullRequest.FindAllString(reply, 5) {
			if !seen[link] {
				seen[link] = true
				out.Outputs = append(out.Outputs, rpc.Output{Thread: t.ID, Path: link, Kind: "link"})
			}
		}
		if t.ReadOnly {
			continue
		}
		dir := folder(p, t)
		files, err := worktree.Changes(dir, t.Base)
		// Without a folder of its own, a thread cannot tell its changes from
		// those of others. Then only the files that it named are shown.
		if err == nil && t.Branch != "" {
			out.Dirty = out.Dirty || worktree.Dirty(dir)
			for _, c := range files {
				if len(out.Outputs) < maxOutputs {
					seen[c.Path] = true
					o := rpc.Output{Thread: t.ID, Path: c.Path, Kind: kindOf(c.Path), Status: c.Status, Added: c.Added, Removed: c.Removed}
					if c.Binary && o.Kind != "image" {
						o.Kind = "binary"
					}
					o.Preview = preview(dir, t.Base, o, len(out.Outputs))
					out.Outputs = append(out.Outputs, o)
				}
			}
		}
		for _, m := range namedFile.FindAllStringSubmatch(reply, 20) {
			name := path.Clean(m[1] + m[2])
			if rel, err := filepath.Rel(dir, name); err == nil && path.IsAbs(name) {
				name = rel
			}
			if seen[name] || len(out.Outputs) >= maxOutputs {
				continue
			}
			if _, err := worktree.Read(dir, name); err == nil {
				seen[name] = true
				o := rpc.Output{Thread: t.ID, Path: name, Kind: kindOf(name)}
				o.Preview = preview(dir, t.Base, o, len(out.Outputs))
				out.Outputs = append(out.Outputs, o)
			}
		}
	}
	return rpc.Response{Task: &out}
}

// preview is a few lines for the small card. Only the first cards get one.
func preview(dir, base string, o rpc.Output, index int) string {
	if index >= 6 || o.Kind == "image" || o.Kind == "binary" || o.Status == "deleted" {
		return ""
	}
	var lines []string
	if o.Status == "changed" {
		diff, err := worktree.Diff(dir, base, o.Path)
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(diff, "\n") {
			if (strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-")) && !strings.HasPrefix(line, "+++") && !strings.HasPrefix(line, "---") {
				lines = append(lines, line)
			}
		}
	} else if b, err := worktree.Read(dir, o.Path); err == nil && worktree.Text(b) {
		lines = strings.Split(string(b), "\n")
	}
	for i, line := range lines {
		lines[i] = shorten(strings.ReplaceAll(line, "\t", "  "), 80)
	}
	return strings.TrimSpace(strings.Join(lines[:min(6, len(lines))], "\n"))
}

// output reads one file of a thread's folder: a changed one as a diff, others
// as they are.
func output(p projects.Project, t projects.Thread, name string) rpc.Response {
	dir := folder(p, t)
	kind := kindOf(name)
	read := func() ([]byte, error) { return worktree.Read(dir, name) }
	if kind == "image" {
		if b, err := read(); err == nil && strings.HasPrefix(http.DetectContentType(b), "image/") {
			return rpc.Response{Kind: "image", Data: b}
		}
		return rpc.Response{Error: "output unavailable"}
	}
	if kind != "doc" {
		if !filepath.IsLocal(name) {
			return rpc.Response{Error: "output unavailable"}
		}
		if diff, err := worktree.Diff(dir, t.Base, name); err == nil && strings.Contains(diff, "\n@@") {
			return rpc.Response{Kind: "diff", Text: diff}
		}
	}
	b, err := read()
	if err == nil && !worktree.Text(b) {
		err = errors.New("binary file")
	}
	if err != nil {
		return rpc.Response{Error: "output unavailable"}
	}
	return rpc.Response{Kind: kind, Text: string(b)}
}
