package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type State struct {
	Active   string
	Projects []Project
	// Version guards one backup before the first write in a newer format. An
	// older superiud drops fields that it does not know.
	Version int `json:",omitempty"`
}

const stateVersion = 8

// ContextFile is a reference relative to the project's root.
type ContextFile struct {
	Path   string
	Pinned bool
}

type Project struct {
	ID, Name, Root, Instructions, Memory string
	Archived                             bool
	Features                             []Feature
	PrimaryID                            string   `json:",omitempty"`
	ProjectThreads                       []Thread `json:",omitempty"`

	// Rev changes with the settings that a form edits, so that two edits of
	// the same thing are noticed and edits of different things never clash.
	Rev int64 `json:",omitempty"`
	// Dispatch says which work goes to which agent. Empty: DefaultDispatch.
	Dispatch string `json:",omitempty"`
	// Held stops reports and new threads: "user" pressed stop all, "loop"
	// means that Loops reports went by without a word from the user.
	Held  string `json:",omitempty"`
	Loops int    `json:",omitempty"`
	// Count is the last thread number given out.
	Count int `json:",omitempty"`
	// NextID becomes the main chat once its input box is there. Trouble says
	// why the last switch failed.
	NextID  string        `json:",omitempty"`
	Trouble string        `json:",omitempty"`
	Leads   []Lead        `json:",omitempty"`
	Reports []Report      `json:",omitempty"`
	Notes   []Note        `json:",omitempty"`
	Files   []ContextFile `json:",omitempty"`

	// Home marks the assistant: the one project that belongs to no code. Its
	// main chat sees all others and passes work on to their main chats.
	Home bool `json:",omitempty"`
	// Pinned projects come first in the sidebar.
	Pinned bool `json:",omitempty"`
	// Asks are what the assistant passed on to this project's main chat.
	Asks []Ask `json:",omitempty"`
	// Requests are recent write request IDs already applied to this project,
	// so a retry after a restart returns success without applying them twice.
	Requests []string `json:",omitempty"`

	// Digest is what a background model made of the project's memory, one
	// "- " line each. Memory stays the user's own: the model only reads it,
	// except for the lines that the main chat added (Notes).
	Digest string `json:",omitempty"`
	// Tidies are the runs that changed something, the newest last.
	Tidies []Tidy `json:",omitempty"`
	// Dropped are lines that the user took out of the digest. They are never
	// written again.
	Dropped []string `json:",omitempty"`
	TidyOff bool     `json:",omitempty"`
	// TidyDue is when something happened that the next run should read,
	// TidyAt when the last run began. Trouble of the last run, if it failed.
	TidyDue     int64  `json:",omitempty"`
	TidyAt      int64  `json:",omitempty"`
	TidyTrouble string `json:",omitempty"`
	// TidySince is kept on disk after a failed or discarded run. It
	// preserves the last successful start for selecting reports on retry.
	TidySince int64 `json:",omitempty"`
	// Tidying travels to the client only.
	Tidying bool `json:",omitempty"`
}

// Tidy is one run of the background model. Before and After are the digest,
// Absorbed the lines of Memory that moved into it. Undo puts all of it back.
type Tidy struct {
	ID    string
	At    int64
	Model string `json:",omitempty"`

	Before   string   `json:",omitempty"`
	After    string   `json:",omitempty"`
	Added    []string `json:",omitempty"`
	Removed  []string `json:",omitempty"`
	Absorbed []Note   `json:",omitempty"`

	InputTokens  int     `json:",omitempty"`
	OutputTokens int     `json:",omitempty"`
	CostUSD      float64 `json:",omitempty"`
	Undone       bool    `json:",omitempty"`
}

// Ask is one thing that the assistant passed on. It is done once the project
// has come to rest and its answer is in a report to the assistant.
type Ask struct {
	ID   string
	At   int64
	Text string `json:",omitempty"`
	Done bool   `json:",omitempty"`
}

// Home is the assistant. A superiud without one leaves it out.
func (state State) Home() (Project, bool) {
	for _, p := range state.Projects {
		if p.Home {
			return p, true
		}
	}
	return Project{}, false
}

// Lead is one stretch of the main chat. The last one is current.
type Lead struct {
	Thread string
	At     int64
	// Soft: only told to direct others, because its CLI cannot enforce that or
	// it was started as an ordinary thread.
	Soft bool `json:",omitempty"`
	// Briefed: the hand-over has been attached to a message.
	Briefed bool `json:",omitempty"`
}

// Report collects what threads said when they stopped. It is on disk before
// it is typed into the main chat.
type Report struct {
	ID    string
	At    int64 // when the last result was added
	Sent  bool  `json:",omitempty"`
	Items []Result
}

type Result struct {
	Thread, Title, State string
	// Project is set when a whole project reports to the assistant. Thread is
	// then its main chat, Title its name, and N is 0.
	Project string `json:",omitempty"`
	N       int
	Text    string   `json:",omitempty"`
	Said    []string `json:",omitempty"`
}

// Note attributes a memory change to a thread. Old is empty for an append,
// including legacy notes. Digest marks notes on the tidy digest. Edits can be
// undone at their exact byte offset.
type Note struct {
	ID, Text string
	Old      string `json:",omitempty"`
	Digest   bool   `json:",omitempty"`
	At       int64
	Thread   string `json:",omitempty"`
	Offset   int    `json:",omitempty"`
	// KeepLF marks an append that reused the body's final newline.
	// Legacy notes default to removing the separator on undo.
	KeepLF bool `json:",omitempty"`
	// A pre-existing lone CR must survive removal of the generated LF.
	KeepCR bool `json:",omitempty"`
	// Join tracks a following append independently of its visible note.
	// Only older edits lack this field. See memory.go.
	Join memoryJoin `json:",omitempty"`
	// ReplacesLF marks an explicit edit that consumed an append's own LF.
	ReplacesLF bool `json:",omitempty"`
}

type Feature struct {
	ID, Title, Notes, Status string
	Threads                  []Thread
	Rev                      int64  `json:",omitempty"`
	Archived                 bool   `json:",omitempty"`
	UpdatedAt                int64  `json:",omitempty"`
	Request                  string `json:",omitempty"`
}

// Progress belongs to one worker turn. Only its rendered line and checklist
// travel to clients, in the live view.
type Progress struct {
	Line  string   `json:",omitempty"`
	Steps []string `json:",omitempty"`
	Done  int      `json:",omitempty"`
}

type Thread struct {
	ID, Agent, Pane string
	CreatedAt       int64 `json:",omitempty"` // ms
	// N is the number that people and the main chat use for a thread.
	N int `json:",omitempty"`
	// Task is what was asked. Briefs name the texts superiud attached to it.
	Task     string   `json:",omitempty"`
	Briefs   []string `json:",omitempty"`
	Model    string   `json:",omitempty"`
	Effort   string   `json:",omitempty"`
	Dir      string   `json:",omitempty"` // empty: the project directory
	Branch   string   `json:",omitempty"`
	Base     string   `json:",omitempty"` // the commit the work started from
	ReadOnly bool     `json:",omitempty"`
	Parent   string   `json:",omitempty"` // the main chat that started it
	Batch    string   `json:",omitempty"` // parent turn that started this worker, empty if unknown
	Led      bool     `json:",omitempty"` // started with the limits of a main chat
	// Record is the provider's session, Request the call that created it.
	Record   string `json:",omitempty"`
	Request  string `json:",omitempty"`
	ACPToken string `json:",omitempty"`
	// Turn identifies the active input, not a follow-up still queued by the CLI.
	// Only digests of provider message IDs are stored. The last turn's record
	// may still be the newest one available after the next delivery.
	Turn         string    `json:",omitempty"`
	TurnMessage  string    `json:",omitempty"`
	PriorMessage string    `json:",omitempty"`
	Progress     *Progress `json:",omitempty"`
	// A CLI can start queued input while the previous result is settling.
	FollowUp    bool  `json:",omitempty"`
	FollowUpEnd int64 `json:",omitempty"`
	// Busy: a turn began at BusyAt whose result has not been reported. Said is
	// what the user told the thread directly since then.
	Busy      bool     `json:",omitempty"`
	BusyAt    int64    `json:",omitempty"`
	StoppedAt int64    `json:",omitempty"`
	Said      []string `json:",omitempty"`
	// Seen is when the user last looked at this thread's result. Queue holds
	// messages that wait for the CLI. Both travel in the live view only.
	Seen        int64      `json:",omitempty"`
	Queue       []Outgoing `json:",omitempty"`
	QueuePaused bool       `json:",omitempty"`
	// QueuePauseSource distinguishes a user's manual Stop ("manual") from a
	// project hold ("project"). Project hold/resume never clears manual pause.
	QueuePauseSource string `json:",omitempty"`
	// Receipts are bounded terminal outcomes for sent-queue item IDs. They
	// keep no message body: the body exists only in Queue until it is typed or
	// discarded. Older receipts fall out once the bounded history is full.
	Receipts []QueueReceipt `json:",omitempty"`
	// ReceiptsOverflow marks a thread whose terminal history is known to be
	// incomplete (older state format or pruned receipts), so absence cannot be
	// reported as proven non-delivery.
	ReceiptsOverflow bool `json:",omitempty"`
	// ReceiptsFloorAt is the server timestamp below which receipt history may
	// be incomplete on this thread (pruning watermark or v5 upgrade time).
	// Receipt history is scoped per thread; an overflow on one thread never
	// makes another thread's unseen ID look absent.
	ReceiptsFloorAt int64 `json:",omitempty"`
}

// Outgoing is a message on its way into a thread's terminal. Its state is on
// disk before the text is typed, so a crash never types it twice.
type Outgoing struct {
	ID, Text string
	State    string // queued, sending, uncertain
	// Mode is empty for internal relays/reports, "user" for the Composer's
	// durable queue and "steer" for an explicit interjection.
	Mode string `json:",omitempty"`
}

// QueueReceipt is the terminal outcome of one sent-queue item ID. It stores no
// text, so receipts do not duplicate queued bodies.
type QueueReceipt struct {
	ID, State string // delivered, discarded
	At        int64  `json:",omitempty"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	state State
}

func Open(path string) (*Store, error) {
	if !filepath.IsAbs(path) || strings.HasSuffix(path, string(os.PathSeparator)) {
		return nil, errors.New("expected an absolute state file path")
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	s := &Store{path: path}
	if err := s.transaction(nil); err != nil {
		return nil, err
	}
	if s.state.Version < stateVersion {
		if err := s.transaction(func(*State) error { return nil }); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Snapshot returns a detached copy as of Open or this store's last successful write.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.state
	out.Projects = slices.Clone(out.Projects)
	for i := range out.Projects {
		p := &out.Projects[i]
		p.ProjectThreads = cloneThreads(p.ProjectThreads)
		p.Asks = slices.Clone(p.Asks)
		p.Files = slices.Clone(p.Files)
		p.Requests = slices.Clone(p.Requests)
		p.Dropped = slices.Clone(p.Dropped)
		p.Tidies = slices.Clone(p.Tidies)
		for j := range p.Tidies {
			t := &p.Tidies[j]
			t.Added, t.Removed = slices.Clone(t.Added), slices.Clone(t.Removed)
			t.Absorbed = slices.Clone(t.Absorbed)
		}
		p.Leads, p.Notes = slices.Clone(p.Leads), slices.Clone(p.Notes)
		p.Reports = slices.Clone(p.Reports)
		for j := range p.Reports {
			p.Reports[j].Items = slices.Clone(p.Reports[j].Items)
		}
		p.Features = slices.Clone(p.Features)
		for j := range p.Features {
			f := &p.Features[j]
			f.Threads = cloneThreads(f.Threads)
		}
	}
	return out
}

func cloneThreads(threads []Thread) []Thread {
	threads = slices.Clone(threads)
	for i := range threads {
		threads[i].Queue = slices.Clone(threads[i].Queue)
		threads[i].Receipts = slices.Clone(threads[i].Receipts)
		threads[i].Briefs = slices.Clone(threads[i].Briefs)
		threads[i].Said = slices.Clone(threads[i].Said)
		if progress := threads[i].Progress; progress != nil {
			copy := *progress
			copy.Steps = slices.Clone(progress.Steps)
			threads[i].Progress = &copy
		}
	}
	return threads
}

// Lock a stable sibling inode because rename replaces the state file itself.
func (s *Store) transaction(change func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	var state State
	info, err := os.Lstat(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if change != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("expected regular state file: %s", s.path)
	default:
		data, err := os.ReadFile(s.path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &state); err != nil {
			return err
		}
		if info.Mode().Perm() != 0600 {
			if err := os.Chmod(s.path, 0600); err != nil {
				return err
			}
		}
	}
	if change != nil {
		if info != nil && state.Version < stateVersion {
			if err := backup(s.path, state.Version); err != nil {
				return err
			}
		}
		if state.Version < stateVersion {
			state.upgrade()
		}
		if err := change(&state); err != nil {
			return err
		}
	}
	if change != nil || info == nil {
		if err := save(s.path, state); err != nil {
			return err
		}
	}
	s.state = state
	return nil
}

// upgrade numbers the threads that exist and gives the main chat its history.
func (state *State) upgrade() {
	previous := state.Version
	state.Version = stateVersion
	for i := range state.Projects {
		p := &state.Projects[i]
		if previous < 8 {
			now := time.Now().UnixMilli()
			heldProject := p.Held != ""
			p.EachThread(func(t *Thread) {
				if previous < 6 {
					// v5 and earlier kept no receipts at all: only IDs newer than
					// the upgrade time (with clock-skew margin) can be proven unseen.
					t.ReceiptsOverflow = true
					if now > t.ReceiptsFloorAt {
						t.ReceiptsFloorAt = now
					}
				} else if t.ReceiptsOverflow || len(t.Receipts) >= keptQueueReceipts {
					// Pruned v6/v7 history: floor is the oldest retained receipt
					// timestamp (or now when nothing was retained).
					t.ReceiptsOverflow = true
					floor := now
					if len(t.Receipts) > 0 && t.Receipts[0].At > 0 && t.Receipts[0].At < floor {
						floor = t.Receipts[0].At
					}
					if floor > t.ReceiptsFloorAt {
						t.ReceiptsFloorAt = floor
					}
				}
				if t.QueuePaused && t.QueuePauseSource == "" {
					if heldProject {
						t.QueuePauseSource = "project"
					} else {
						t.QueuePauseSource = "manual"
					}
				}
			})
		}
		for j := range p.Features {
			for k := range p.Features[j].Threads {
				if t := &p.Features[j].Threads[k]; t.N == 0 {
					p.Count++
					t.N = p.Count
				}
			}
		}
		if p.PrimaryID != "" && len(p.Leads) == 0 {
			p.Leads = []Lead{{Thread: p.PrimaryID, Soft: true}}
		}
	}
}

func backup(path string, version int) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(fmt.Sprintf("%s.v%d.bak", path, max(version, 1)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func save(path string, state State) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".projects-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(state)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
