package rpc

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Note patches a worker's progress. Nil means omitted, including for Done
// where zero explicitly starts the list over.
type Note struct {
	Line  *string  `json:",omitempty"`
	Steps []string `json:",omitempty"`
	Done  *int     `json:",omitempty"`
}

const MaxSteps = 32

// Validate checks a patch on both sides of the socket. The server also checks
// a standalone Done against the stored list inside the write transaction.
func (n *Note) Validate() error {
	if n == nil || n.Line == nil && n.Steps == nil && n.Done == nil {
		return errors.New("请提供 --line、--step 或 --done")
	}
	valid := func(s string) bool {
		return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 200 &&
			strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.ContainsAny(s, "\u2028\u2029")
	}
	if n.Line != nil && !valid(*n.Line) {
		return errors.New("--line 需要 1 到 200 个字符的单行文字")
	}
	if n.Steps != nil && (len(n.Steps) == 0 || len(n.Steps) > MaxSteps) {
		return errors.New("请提供 1 到 32 个步骤")
	}
	for _, step := range n.Steps {
		if !valid(step) {
			return errors.New("每个 --step 需要 1 到 200 个字符的单行文字")
		}
	}
	if n.Done != nil && (*n.Done < 0 || *n.Done > MaxSteps || n.Steps != nil && *n.Done > len(n.Steps)) {
		return errors.New("--done 应在 0 和步骤总数之间")
	}
	return nil
}
