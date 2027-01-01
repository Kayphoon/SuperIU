// Package server owns the dev-side project store and thread operations.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

type Runner struct {
	Tidy  func(ctx context.Context, system, prompt string) (harness.TidyResult, error)
	Start func(harness.Spec) (string, error)
	Send  func(handle, text string) error
	// Write types into a dialog that is open. Key presses keys in order.
	Write    func(handle, text string) error
	Key      func(handle string, keys ...string) error
	Screen   func(handle string) (string, error)
	Messages func(root, agent, handle, session, after string) (harness.Page, error)
	// Interrupt stops the current turn. End closes the program.
	Interrupt func(handle string) error
	End       func(handle string) error
	// Observe looks at many threads at once. Session is the provider's ID,
	// Terminal the ID that programs in the terminal see.
	Observe  func(handles []string) ([]harness.Observation, error)
	Session  func(handle string) string
	Terminal func(handle string) string
	Answer   func(handle, item, choice, text string) error
	Token    func(handle string) string
}

type Server struct {
	// Dir holds the worktrees. Without it every thread uses the project folder.
	Dir string
	// Command starts superiud in a shell, for the main chat to dispatch with.
	Command string

	store       *projects.Store
	run         Runner
	live        liveState
	calls       calls
	queueIDs    sync.Mutex        // guards only in-memory queueClaims map (microseconds; never disk, locks or IO)
	queueClaims map[string]string // in-flight item ID -> threadID target claim
	background  sync.WaitGroup
	tidier      tidyState
}

func New(store *projects.Store, run Runner) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{tidier: tidyState{ctx: ctx, cancel: cancel}, store: store, run: run, live: newLive(), calls: calls{known: map[string]*call{}}}
}

// Wait waits for queued deliveries and background memory work.
func (s *Server) Wait() { s.background.Wait() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != rpc.Endpoint {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if len(r.Header.Values("Origin")) != 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	var req *rpc.Request
	if dec.Decode(&req) != nil || req == nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// Once accepted, execution belongs to the daemon even if SSH disconnects.
	resp := s.once(*req)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(resp)
}

// Only edit detached snapshots. Execution always uses the private store values.
func (s *Server) snapshot() rpc.Response {
	// Take the cursor first. A change in between then shows up at the next watch.
	s.live.mu.Lock()
	cursor := s.live.cursor()
	view := make(map[string]rpc.Live, len(s.live.records))
	for id, r := range s.live.records {
		if r.view.Thread != "" || r.recoverErr != "" {
			v := r.view
			v.Todos = slices.Clone(v.Todos)
			v.QueueRecoverError = r.recoverErr
			view[id] = v
		}
	}
	s.live.mu.Unlock()
	state := s.store.Snapshot()
	s.tidier.mu.Lock()
	running := s.tidier.project
	for i := range state.Projects {
		p := &state.Projects[i]
		p.Tidying = p.ID == running
		if s.tidier.unsaved[p.ID] != 0 {
			p.TidyTrouble = "整理结果未能保存，请检查磁盘空间和权限。"
		}
	}
	s.tidier.mu.Unlock()
	for i := range state.Projects {
		p := &state.Projects[i]
		p.TidySince = 0
		for j := 0; j+1 < len(p.Tidies); j++ {
			p.Tidies[j].Before, p.Tidies[j].After = "", ""
		}
		for j := range p.Asks {
			line, _, _ := strings.Cut(p.Asks[j].Text, "\n")
			p.Asks[j].Text = shorten(line, 120)
		}
		p.EachThread(func(t *projects.Thread) {
			v, ok := view[t.ID]
			if t.Pane == "" {
				// Its program is being started, or superiud stopped before that.
				v, ok = rpc.Live{Thread: t.ID, State: "ended", Since: t.CreatedAt}, true
				if s.live.isStarting(t.ID) {
					v.State = "starting"
				}
			}
			// The queue on disk is newer than the last look.
			if len(t.Queue) > 0 && !ok {
				v, ok = rpc.Live{Thread: t.ID, State: "starting"}, true
				if f := p.Owner(t.ID); p.Archived || f != nil && f.Archived {
					v.State = "ended"
				}
			}
			for i := range t.Queue {
				m := &t.Queue[i]
				m.Text = unbrief(*t, m.Text)
				if id, body := relayBody(p, m.Text); id != "" && id == m.ID {
					m.Text = body
				}
			}
			if v.Queue = t.Queue; ok || t.Progress != nil || v.QueueRecoverError != "" || p.Held != "" {
				v.QueuePaused = t.QueuePaused
				v.QueueProjectHeld = p.Held != ""
				view[t.ID] = withProgress(v, *t)
			}
			// These stay on this machine, or travel in the live view.
			t.Pane, t.Queue, t.Seen, t.Record, t.Request, t.ACPToken, t.Said, t.Busy, t.BusyAt = t.ID, nil, 0, "", "", "", nil, false, 0
			t.Receipts = nil
			t.Turn, t.TurnMessage, t.PriorMessage, t.Progress = "", "", "", nil
			t.FollowUp, t.FollowUpEnd = false, 0
		})
		for j := range p.Features {
			p.Features[j].Request = ""
		}
		for j := range p.Reports {
			for k := range p.Reports[j].Items {
				p.Reports[j].Items[k].Text, p.Reports[j].Items[k].Said = "", nil
			}
		}
	}
	data, _ := json.Marshal(state)
	sum := sha256.Sum256(data)
	return rpc.Response{State: &state, Revision: hex.EncodeToString(sum[:]), Protocol: rpc.Protocol, Cursor: cursor, Live: view}
}

func (s *Server) call(q rpc.Request) rpc.Response {
	if q.Terminal != "" {
		switch q.Op {
		case "lead", "note", "mcpInfo", "mcpRead", "mcpAdd", "mcpEdit":
		default:
			return rpc.Response{Error: "终端只能通过 lead 命令操作项目"}
		}
	}
	switch q.Op {
	case "dirs":
		return directories(q.Root)
	case "snapshot":
		return s.snapshot()
	case "watch":
		return s.watch(q)
	case "hook":
		return s.hook(q)
	case "lead":
		return s.lead(q)
	case "note":
		return s.note(q)
	case "mcpInfo":
		return s.mcpInfo(q)
	case "mcpRead":
		return s.mcpRead(q)
	case "mcpAdd":
		return s.mcpAdd(q)
	case "mcpEdit":
		return s.mcpEdit(q)
	case "editMemory":
		return s.editMemory(q)
	case "projectDiff":
		return s.projectDiff(q)
	case "readFile":
		return s.readFile(q)
	case "listProjectFiles":
		return s.listProjectFiles(q)
	case "writeFile":
		return s.writeFile(q)
	case "searchMessages":
		return s.searchMessages(q)
	}
	state := s.store.Snapshot()
	var p projects.Project
	for _, candidate := range state.Projects {
		if candidate.ID == q.Project && q.Project != "" {
			p = candidate
			break
		}
	}
	if q.Op != "create" && p.ID == "" {
		if q.Project == "" {
			return rpc.Response{Error: "unknown operation or project"}
		}
		return s.changed("", errors.New("unknown project"))
	}
	if p.Archived && !q.Reads() && !(q.Op == "archive" && !q.Archived) {
		return s.changed("", errors.New("project archived"))
	}
	// Each case locks no more than its own thread. The store checks versions.
	var id string
	var err error
	switch q.Op {
	case "create":
		id, err = s.store.Create(q.Name, q.Root)
	case "tidy":
		err = s.startTidy(p.ID, true)
	case "autoTidy", "undoTidy", "dropDigest":
		err = s.store.Change(p.ID, func(p *projects.Project) error {
			if p.Home || p.Archived {
				return errTidyProject
			}
			switch q.Op {
			case "undoTidy":
				return p.UndoTidy(q.Item)
			case "dropDigest":
				return p.DropDigest(q.Text)
			default:
				p.TidyOff = q.TidyOff
				return nil
			}
		})
	case "pin":
		err = s.store.Pin(p.ID, q.Pinned)
	case "archive":
		err = s.store.Archive(p.ID, q.Archived)
	case "update":
		err = s.store.Update(p.ID, q.Rev, q.Name, q.Instructions, q.Memory, q.Dispatch)
	case "updateContext", "addFile", "pinFile", "removeFile":
		err = s.store.Change(p.ID, func(current *projects.Project) error {
			if current.Root != p.Root || q.Root != "" || q.Thread != "" || q.Paths != nil {
				return errors.New("项目上下文参数无效")
			}
			if current.RequestDone(q.RequestID) {
				return nil
			}
			var changeErr error
			switch q.Op {
			case "updateContext":
				changeErr = current.UpdateContext(q.Rev, q.Instructions, q.Memory)
			case "addFile":
				changeErr = current.AddFiles([]string{q.Path}, q.Pinned)
			case "pinFile":
				changeErr = current.PinFile(q.Path, q.Pinned)
			default:
				changeErr = current.RemoveFile(q.Path)
			}
			if changeErr == nil {
				current.MarkRequest(q.RequestID)
			}
			return changeErr
		})
	case "addFeature":
		id, err = s.store.AddFeature(p.ID, q.Title, q.Notes, q.RequestID)
	case "updateFeature":
		err = s.store.UpdateFeature(p.ID, q.Feature, q.Rev, q.Title, q.Notes)
	case "setStatus":
		err = s.store.SetStatus(p.ID, q.Feature, q.Status)
	case "archiveFeature":
		err = s.archiveFeature(p, q.Feature, q.Archived)
	case "start":
		id, err = s.start(p, q)
	case "switchLead":
		id, err = s.switchLead(p, q)
	case "cancelSwitch":
		err = s.cancelSwitch(p)
	case "hold":
		err = s.hold(p, "user")
	case "resume":
		err = s.resume(p)
	case "remember":
		err = s.store.Change(p.ID, func(current *projects.Project) error {
			if current.Home || current.Archived || q.Thread != "" {
				return errors.New("project context unavailable")
			}
			if current.RequestDone(q.RequestID) {
				return nil
			}
			_, err := current.Remember(q.Text)
			if err == nil {
				current.MarkRequest(q.RequestID)
			}
			return err
		})
	case "forget":
		err = s.store.Change(p.ID, func(p *projects.Project) error { return p.Forget(q.Item) })
	case "task":
		return s.task(p, q)
	case "setPrimary", "revive", "output", "screen", "messages", "seen", "send", "key", "answer", "stop", "resend", "discard", "enqueue", "steer", "editQueued", "resumeQueue", "queueStatus":
		t, ok := p.Thread(q.Thread)
		if !ok || q.Feature != "" && !inFeature(p, q.Feature, t.ID) {
			return s.changed("", errors.New("unknown thread in project"))
		}
		switch q.Op {
		case "setPrimary":
			err = s.store.Change(p.ID, func(p *projects.Project) error { return p.SetLead(t.ID, soft(t)) })
		case "revive":
			err = s.revive(p, t, q)
		default:
			return s.execute(p, t, q)
		}
	default:
		return rpc.Response{Error: "unknown operation"}
	}
	return s.changed(id, err)
}

// changed answers a write with the state after it.
func (s *Server) changed(id string, err error) rpc.Response {
	s.live.bump()
	s.live.poke()
	out := s.snapshot()
	out.ID = id
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

func (s *Server) execute(p projects.Project, t projects.Thread, q rpc.Request) rpc.Response {
	var out rpc.Response
	var err error
	switch q.Op {
	case "output":
		return output(p, t, q.Path)
	case "messages":
		page, err := s.run.Messages(folder(p, t), t.Agent, t.Pane, t.Record, q.After)
		if err != nil {
			return rpc.Response{Error: "no unambiguous current session record"}
		}
		return rpc.Response{Messages: fold(p, t, page.Messages), Next: page.Next, Reset: page.Reset, More: page.More}
	case "seen":
		now := time.Now().UnixMilli()
		err = s.store.ChangeThread(t.ID, func(t *projects.Thread) error { t.Seen = now; return nil })
		s.live.poke()
	case "queueStatus":
		return s.queueStatus(p, t, q)
	case "resend":
		return s.resendQueuedMessage(p, t, q)
	case "discard":
		return s.discardQueuedMessage(p, t, q)
	case "enqueue":
		return s.enqueueMessage(p, t, q)
	case "steer":
		return s.steerMessage(p, t, q)
	case "editQueued":
		return s.editQueuedMessage(p, t, q)
	case "resumeQueue":
		return s.resumeQueueMessage(p, t)
	case "send":
		return s.send(p, t, q.Text)
	case "answer":
		return s.answer(t, q)
	}
	if t.Pane == "" && (q.Op == "screen" || q.Op == "key" || q.Op == "stop") {
		return rpc.Response{Error: q.Op + " failed"}
	}
	switch q.Op {
	case "stop":
		err = s.stop(t)
	case "key":
		lock := s.live.thread(t.ID)
		lock.Lock()
		err = s.run.Key(t.Pane, q.Key)
		lock.Unlock()
		s.live.poke()
	case "screen":
		out.Text, err = s.run.Screen(t.Pane)
	}
	// Runner diagnostics and partial output can contain private handles.
	if err != nil {
		return rpc.Response{Error: q.Op + " failed"}
	}
	return out
}

func directories(root string) rpc.Response {
	var err error
	if root == "" {
		root, err = os.UserHomeDir()
	}
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return rpc.Response{Error: err.Error()}
	}
	out := rpc.Response{Root: root, Dirs: []string{}}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out.Dirs = append(out.Dirs, filepath.Join(root, e.Name()))
		}
	}
	return out
}
