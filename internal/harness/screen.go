package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// Option is one row of a choice on a terminal screen.
type Option struct {
	Label, Detail string
	// Recommended is set only when the agent itself said so.
	Recommended bool `json:",omitempty"`
	// Write marks the row that takes the user's own words.
	Write bool `json:",omitempty"`
}

// Ask is what a thread waits on the user for. ID names the question by what it
// says, so an answer to one question is never given to the next.
type Ask struct {
	ID, Question, Detail string
	Options              []Option
	// Approval asks to allow something. The client never preselects it.
	Approval bool `json:",omitempty"`
	// Cursor is the row the terminal currently highlights.
	Cursor int `json:"-"`
}

var (
	numberedRow = regexp.MustCompile(`^(\s*[│┃]?\s*)([❯›>→]\s*)?(\d{1,2})[.)](?:\s+(.*))?$`)
	plainRow    = regexp.MustCompile(`^(\s*)([❯›>→]\s+)?((?:Yes|No)\b.*)$`)
	checkbox    = regexp.MustCompile(`^\[[ xX✓✔]\]\s`)
	promptRow   = regexp.MustCompile(`^\s*[│┃]?\s*[❯›>](?:\s|$)`)
	keysRow     = regexp.MustCompile(`(?i)(\b(enter|return|esc|tab|space)\b|↑/↓|⏎|↵|\bf full diff\b|for shortcuts)`)
	loginRow    = regexp.MustCompile(`(?i)^\s*(select login method:|paste code here if prompted|(login successful\. )?press (enter|return) to continue(…|\.{3})?\s*$)`)
	recommended = regexp.MustCompile(`(?i)\s*[(（](recommended|推荐)[)）]\s*`)
	approvalRow = regexp.MustCompile(`(?i)^(yes|no|allow|deny|approve|reject|proceed|cancel)\b`)
	questionNo  = regexp.MustCompile(`^Question \d+/(\d+):\s*`)
)

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// A rule separates panels. Claude uses dashed ones inside an approval.
func rule(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) >= 9 && strings.Trim(s, "─━═╌┄") == ""
}

// ReadScreen finds the choice waiting at the bottom of a terminal screen. The
// second result reports a wait that has no choice SuperIU can answer, such as
// signing in or ticking several boxes, which needs the terminal view.
// A numbered list in a finished reply is not a choice: a highlighted row is
// required, and an input box below it means that the list has scrolled past.
func ReadScreen(screen string) (*Ask, bool) {
	lines := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	first, last, ask := numberedChoice(lines)
	if ask == nil {
		first, last, ask = plainChoice(lines)
	}
	if ask == nil || !openBelow(lines[last+1:]) {
		return nil, loginOpen(lines)
	}
	for _, o := range ask.Options {
		if checkbox.MatchString(o.Label) {
			return nil, true
		}
	}
	for i := range ask.Options {
		o := &ask.Options[i]
		if recommended.MatchString(o.Label) {
			o.Label, o.Recommended = strings.TrimSpace(recommended.ReplaceAllString(o.Label, " ")), true
		}
		low := strings.ToLower(o.Label)
		o.Write = strings.HasPrefix(low, "type something") || strings.HasPrefix(low, "write-in") || strings.HasPrefix(low, "other")
		if o.Label == "" {
			o.Label, o.Detail = o.Detail, ""
		}
	}
	ask.Question, ask.Detail = above(lines[:first])
	if m := questionNo.FindStringSubmatch(ask.Question); m != nil {
		// Several questions in one dialog share keys that move between them.
		if m[1] != "1" {
			return nil, true
		}
		ask.Question = questionNo.ReplaceAllString(ask.Question, "")
	}
	ask.Approval = len(ask.Options) > 0
	for _, o := range ask.Options {
		ask.Approval = ask.Approval && approvalRow.MatchString(o.Label)
	}
	h := sha256.New()
	h.Write([]byte(ask.Question + "\x00" + ask.Detail))
	for _, o := range ask.Options {
		if !o.Write { // The row shows what was typed in it so far.
			h.Write([]byte("\x00" + o.Label + "\x01" + o.Detail))
		}
	}
	ask.ID = hex.EncodeToString(h.Sum(nil)[:8])
	return ask, false
}

var (
	allowQuestion = regexp.MustCompile(`(?i)^\s*Allow\s+[a-z][\w.-]*\?\s*$`)
	allowCursor   = regexp.MustCompile(`^\s*[→❯›>]\s+(Allow|Allow all for this session|Deny)\s*$`)
	allowOption   = regexp.MustCompile(`^\s+(Allow|Allow all for this session|Deny)\s*$`)
	allowKeys     = regexp.MustCompile(`(?i)navigate\s+enter\s+select\s+escape/ctrl\+c\s+cancel`)
)

// ScreenApprovalPending reports Pi's unnumbered Allow/Deny permission selector
// without turning it into a structured Ask. The WebUI must not submit an
// answer for a terminal-only dialog; this only lets the status line tell the
// user that a real permission request waits in the terminal.
func ScreenApprovalPending(screen string) bool {
	lines := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	hint := -1
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-8; i-- {
		if allowKeys.MatchString(strings.TrimSpace(lines[i])) {
			hint = i
			break
		}
	}
	if hint < 0 {
		return false
	}
	question := -1
	for i := hint - 1; i >= 0 && i >= hint-14; i-- {
		if allowQuestion.MatchString(lines[i]) {
			question = i
			break
		}
	}
	if question < 0 {
		return false
	}
	allow, deny, cursor := false, false, false
	for i := question + 1; i < hint; i++ {
		line := lines[i]
		label := ""
		isCursor := false
		if m := allowCursor.FindStringSubmatch(line); m != nil {
			label, isCursor = m[1], true
		} else if m := allowOption.FindStringSubmatch(line); m != nil {
			label = m[1]
		} else {
			continue
		}
		if strings.HasPrefix(label, "Allow") {
			allow = true
		}
		if label == "Deny" {
			deny = true
		}
		if isCursor {
			cursor = true
		}
	}
	return allow && deny && cursor
}

func numberedChoice(lines []string) (int, int, *Ask) {
	type row struct {
		line, number int
		cursor       bool
		label        string
	}
	var rows []row
	for i := len(lines) - 1; i >= 0; i-- {
		m := numberedRow.FindStringSubmatch(lines[i])
		if m == nil {
			// Descriptions and wrapped labels sit between rows.
			if len(rows) > 0 && (rule(lines[i]) && rows[0].number == 1 || rows[0].line-i > 8) {
				break
			}
			continue
		}
		n := int(m[3][0] - '0')
		if len(m[3]) == 2 {
			n = n*10 + int(m[3][1]-'0')
		}
		if len(rows) > 0 && n != rows[0].number-1 {
			break
		}
		rows = append([]row{{i, n, m[2] != "", strings.TrimSpace(m[4])}}, rows...)
		if n == 1 {
			break
		}
	}
	if len(rows) < 2 || rows[0].number != 1 {
		return 0, 0, nil
	}
	ask := &Ask{Cursor: -1}
	last := rows[len(rows)-1].line
	for i, r := range rows {
		o := Option{Label: r.label}
		end := len(lines)
		if i+1 < len(rows) {
			end = rows[i+1].line
		}
		var more []string
		for _, line := range lines[r.line+1 : end] {
			if blank(line) || rule(line) || i+1 == len(rows) && keysRow.MatchString(line) || promptRow.MatchString(line) {
				break
			}
			more = append(more, strings.Trim(line, " │┃"))
			if i+1 == len(rows) {
				last++
			}
		}
		o.Detail = strings.Join(more, " ")
		if r.cursor {
			if ask.Cursor >= 0 {
				return 0, 0, nil
			}
			ask.Cursor = i
		}
		ask.Options = append(ask.Options, o)
	}
	if ask.Cursor < 0 {
		return 0, 0, nil
	}
	return rows[0].line, last, ask
}

// Folder trust dialogs of Claude Code and agy have no numbers.
func plainChoice(lines []string) (int, int, *Ask) {
	last := len(lines) - 1
	for last >= 0 && !plainRow.MatchString(lines[last]) {
		last--
	}
	first := last
	for first > 0 && plainRow.MatchString(lines[first-1]) {
		first--
	}
	if last < 1 || first == last {
		return 0, 0, nil
	}
	ask := &Ask{Cursor: -1}
	yes, no := false, false
	for i, line := range lines[first : last+1] {
		m := plainRow.FindStringSubmatch(line)
		if m[2] != "" {
			ask.Cursor = i
		}
		yes, no = yes || strings.HasPrefix(m[3], "Yes"), no || strings.HasPrefix(m[3], "No")
		ask.Options = append(ask.Options, Option{Label: strings.TrimSpace(m[3])})
	}
	if ask.Cursor < 0 || !yes || !no {
		return 0, 0, nil
	}
	return first, last, ask
}

// Below an open choice there are only key hints and a status line.
func openBelow(lines []string) bool {
	n := 0
	for _, line := range lines {
		if promptRow.MatchString(line) {
			return false
		}
		if !blank(line) && !rule(line) {
			n++
		}
	}
	return n <= 4
}

func loginOpen(lines []string) bool {
	for i, seen := len(lines)-1, 0; i >= 0 && seen < 10; i-- {
		if blank(lines[i]) {
			continue
		}
		if seen++; loginRow.MatchString(lines[i]) {
			return openBelow(lines[i+1:]) || strings.Contains(strings.ToLower(lines[i]), "login method")
		}
	}
	return false
}

// The nearest paragraph is the question. The panel above it is the detail.
func above(lines []string) (string, string) {
	end := len(lines)
	for end > 0 && (blank(lines[end-1]) || rule(lines[end-1])) {
		end--
	}
	start := end
	for start > 0 && end-start < 4 && !blank(lines[start-1]) && !rule(lines[start-1]) {
		start--
	}
	var question, detail []string
	for _, line := range lines[start:end] {
		question = append(question, strings.TrimSpace(strings.Trim(line, " │┃╭╰")))
	}
	for i := start - 1; i >= 0 && start-i <= 24; i-- {
		solid := strings.TrimSpace(lines[i])
		if len(solid) >= 60 && strings.Trim(solid, "─━═") == "" {
			break
		}
		if promptRow.MatchString(lines[i]) || strings.HasPrefix(solid, "●") || strings.HasPrefix(solid, "⏺") || strings.HasPrefix(solid, "⎿") {
			break
		}
		if !rule(lines[i]) {
			detail = append([]string{strings.TrimRight(strings.TrimLeft(lines[i], " │┃"), " │┃")}, detail...)
		}
	}
	asked := strings.Join(question, " ")
	if strings.ContainsAny(asked, "?？") {
		return asked, strings.TrimSpace(strings.Join(detail, "\n"))
	}
	// Codex and folder trust dialogs ask first, then show what it is about.
	for i, line := range detail {
		if line = strings.TrimSpace(line); strings.HasSuffix(line, "?") || strings.HasSuffix(line, "？") {
			rest := strings.TrimSpace(strings.Join(detail[i+1:], "\n"))
			return line, strings.TrimSpace(rest + "\n" + strings.Join(question, "\n"))
		}
	}
	return asked, strings.TrimSpace(strings.Join(detail, "\n"))
}
