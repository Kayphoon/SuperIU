package server

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
)

func TestTidyPromptSources(t *testing.T) {
	s, f, _ := liveServer(t)
	p := projects.Project{
		Memory: "手写内容\n- 保持单行\n- 用户纠正过", Digest: "- 已有结论", Dropped: []string{"- 删除的条目"},
		Notes:  []projects.Note{{ID: "one", Text: "保持单行"}, {ID: "two", Text: "旧的写法"}},
		TidyAt: 8, Tidies: []projects.Tidy{{Undone: true, After: "- 撤回的内容"}},
		PrimaryID: "m", ProjectThreads: []projects.Thread{{ID: "m", Pane: "main"}},
		Reports: []projects.Report{
			{At: 8, Items: []projects.Result{{Text: "旧回报"}}},
			{At: 9, Items: []projects.Result{{N: 1, Title: "查状态", Text: "新回报", Said: []string{"用户补充"}}}},
		},
	}
	for i := range 31 {
		f.pages["main"] = append(f.pages["main"], harness.Message{Role: "user", Text: fmt.Sprintf("发言%02d", i) + strings.Repeat("字", 800) + "超长消息尾"})
	}
	prompt, notes := s.tidyPrompt(p)
	if len(notes) != 1 || notes[0] != p.Notes[0] || strings.Count(prompt, "保持单行") != 1 || strings.Count(prompt, "用户：发言") != 30 {
		t.Fatal(notes, prompt)
	}
	for _, want := range []string{"用户手写，只读）\n手写内容\n- 用户纠正过", "待归并记录\n- 保持单行", "已有结论", "删除的条目", "不要照原样再做", "撤回的内容", "查状态", "新回报", "用户补充", "发言01", "发言30"} {
		if !strings.Contains(prompt, want) {
			t.Error("missing", want)
		}
	}
	for _, bad := range []string{"旧的写法", "旧回报", "发言00", "超长消息尾"} {
		if strings.Contains(prompt, bad) {
			t.Error("unexpected", bad)
		}
	}
	for _, msg := range strings.Split(prompt, "\n\n") {
		if text, ok := strings.CutPrefix(msg, "用户："); ok && utf8.RuneCountInString(text) > 800 {
			t.Fatal("long message")
		}
	}
}

func TestTidyPromptLimits(t *testing.T) {
	p := projects.Project{Memory: strings.Repeat("手", 9000)}
	report := projects.Report{At: 10}
	for i := range 22 {
		report.Items = append(report.Items, projects.Result{N: i + 1, Text: strings.Repeat("事", 1600)})
	}
	p.Reports = []projects.Report{report}
	results := strings.Split(tidyResults(p), "\n\n")
	if len(results) != 20 || !strings.HasPrefix(results[0], "#3 ") || !strings.HasPrefix(results[19], "#22 ") {
		t.Fatal("not the last 20 results")
	}
	for _, line := range results {
		if utf8.RuneCountInString(line) > 1500 {
			t.Fatal("long result")
		}
	}
	for i := range 100 {
		n := projects.Note{ID: fmt.Sprint(i), Text: fmt.Sprintf("细节%02d", i) + strings.Repeat("x", 1800)}
		p.Notes = append(p.Notes, n)
		p.Memory += "\n- " + n.Text
	}
	prompt, notes := (&Server{}).tidyPrompt(p)
	if len(notes) == 0 || len(notes) >= len(p.Notes) || utf8.RuneCountInString(prompt) > tidyPromptLimit || strings.Count(prompt, "细节") != len(notes) {
		t.Fatal(len(notes), utf8.RuneCountInString(prompt))
	}
	for _, note := range notes {
		if !strings.Contains(prompt, "- "+note.Text) {
			t.Fatal("partial note", note.ID)
		}
	}
}

func TestParseDigest(t *testing.T) {
	for _, bad := range []string{"", "- ", " - 内容", "-内容", "前言\n- 一", "- 一\n\n- 二", "- 一\n无变化", "无变化。", "- 不可见\x00", strings.Repeat("- 一\n", 41), "- " + strings.Repeat("字", 2999)} {
		if got, same, err := parseDigest(bad); err == nil || same || got != "" {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, good := range []string{"- 一\n- 二", strings.TrimSuffix(strings.Repeat("- 一\n", 40), "\n"), "- " + strings.Repeat("字", 2998)} {
		if got, same, err := parseDigest(strings.ReplaceAll(good, "\n", "\r\n") + "\r\n"); err != nil || same || got != good {
			t.Fatal(got, same, err)
		}
	}
	if got, same, err := parseDigest("无变化\n"); err != nil || !same || got != "" {
		t.Fatal(got, same, err)
	}
}

func TestDigestBriefs(t *testing.T) {
	s, _, _ := liveServer(t)
	p := projects.Project{Memory: "手写内容", Digest: "- 整理内容"}
	_, worker := s.workerBrief(p, nil, projects.Thread{})
	_, lead := s.leadBrief(p)
	for _, brief := range []string{worker, lead} {
		if !strings.Contains(brief, "## 项目记忆\n手写内容\n\n## 整理出的记忆（后台模型自动归纳，和项目记忆冲突时以项目记忆为准）\n- 整理内容") {
			t.Fatal(brief)
		}
	}
	p.Home = true
	_, home := s.homeBrief(p)
	if strings.Contains(home, "整理出的记忆") || strings.Contains(home, p.Digest) {
		t.Fatal(home)
	}
}
