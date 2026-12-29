package projects

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMemoryReadAndEdit(t *testing.T) {
	p := Project{
		Memory: "- handwritten one\n\n- handwritten two",
		Digest: "- digested one\n- digested two",
	}
	note, err := p.Remember("agent note one")
	if err != nil {
		t.Fatal(err)
	}

	hw, notes, digest := p.MemoryRead()
	if !slices.Equal(hw, []string{"handwritten one", "handwritten two"}) {
		t.Fatalf("handwritten = %v", hw)
	}
	if !slices.Equal(notes, []string{"agent note one"}) {
		t.Fatalf("notes = %v", notes)
	}
	if !slices.Equal(digest, []string{"digested one", "digested two"}) {
		t.Fatalf("digest = %v", digest)
	}

	// Handwritten lines cannot be edited.
	if _, err := p.MemoryEdit("handwritten one", "edited"); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("expected read-only error, got %v", err)
	}

	// Missing lines return error.
	if _, err := p.MemoryEdit("does not exist", "edited"); err == nil {
		t.Fatal("expected error for missing line")
	}

	// Edit agent note (with "- " prefix and extra whitespace normalization).
	editedNote, err := p.MemoryEdit("- agent   note one", "agent note updated")
	if err != nil {
		t.Fatal(err)
	}
	if editedNote.Old != "agent note one" || editedNote.Text != "agent note updated" || editedNote.Digest {
		t.Fatalf("unexpected editedNote: %+v", editedNote)
	}
	if !hasLine(p.Memory, "- agent note updated") || hasLine(p.Memory, "- agent note one") {
		t.Fatalf("memory not updated: %q", p.Memory)
	}
	if slices.ContainsFunc(p.Notes, func(n Note) bool { return n.ID == note.ID }) {
		t.Fatalf("old note %q should have been replaced", note.ID)
	}

	// Undo agent note edit via Forget.
	if err := p.Forget(editedNote.ID); err != nil {
		t.Fatal(err)
	}
	if !hasLine(p.Memory, "- agent note one") || hasLine(p.Memory, "- agent note updated") {
		t.Fatalf("memory not restored on Forget: %q", p.Memory)
	}
	if len(p.Notes) != 0 {
		t.Fatalf("expected notes empty after Forget, got %+v", p.Notes)
	}

	// Edit digest line -> records Dropped and Digest=true Note.
	digestNote, err := p.MemoryEdit("digested one", "digested updated")
	if err != nil {
		t.Fatal(err)
	}
	if !digestNote.Digest || digestNote.Old != "digested one" || digestNote.Text != "digested updated" {
		t.Fatalf("unexpected digestNote: %+v", digestNote)
	}
	if !hasLine(p.Digest, "- digested updated") || hasLine(p.Digest, "- digested one") {
		t.Fatalf("digest not updated: %q", p.Digest)
	}
	if !slices.Equal(p.Dropped, []string{"- digested one"}) {
		t.Fatalf("Dropped = %v", p.Dropped)
	}

	// Undo digest edit via Forget -> restores Digest and removes from Dropped.
	if err := p.Forget(digestNote.ID); err != nil {
		t.Fatal(err)
	}
	if !hasLine(p.Digest, "- digested one") || hasLine(p.Digest, "- digested updated") {
		t.Fatalf("digest not restored on Forget: %q", p.Digest)
	}
	if len(p.Dropped) != 0 {
		t.Fatalf("Dropped not cleared on Forget: %v", p.Dropped)
	}
}

func TestForgetAddedNote(t *testing.T) {
	p := Project{}
	n, err := p.Remember("temporary note")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Forget(n.ID); err != nil {
		t.Fatal(err)
	}
	if hasLine(p.Memory, "- temporary note") || len(p.Notes) != 0 {
		t.Fatalf("Forget did not remove added note: memory=%q notes=%+v", p.Memory, p.Notes)
	}
}

func TestStoreUpdatePreservesDigestNotes(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var memNoteID, digestNoteID string
	err = store.Change(id, func(p *Project) error {
		p.Digest = "- digested line"
		n1, err := p.Remember("agent line")
		if err != nil {
			return err
		}
		memNoteID = n1.ID
		n2, err := p.MemoryEdit("digested line", "digested edited")
		if err != nil {
			return err
		}
		digestNoteID = n2.ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	snap := store.Snapshot()
	var p Project
	for _, cand := range snap.Projects {
		if cand.ID == id {
			p = cand
		}
	}
	// Update memory to remove agent line, while digest remains intact.
	if err := store.Update(id, p.Rev, p.Name, p.Instructions, "- user line", p.Dispatch); err != nil {
		t.Fatal(err)
	}

	snap = store.Snapshot()
	for _, cand := range snap.Projects {
		if cand.ID == id {
			p = cand
		}
	}
	if slices.ContainsFunc(p.Notes, func(n Note) bool { return n.ID == memNoteID }) {
		t.Fatal("removed memory note should be pruned on Update")
	}
	if !slices.ContainsFunc(p.Notes, func(n Note) bool { return n.ID == digestNoteID }) {
		t.Fatal("digest note should be preserved on Update")
	}
}

func TestTidyAndMemoryEditBoundaries(t *testing.T) {
	p := Project{
		ID:     "p1",
		Name:   "proj",
		Root:   "/tmp/p1",
		Memory: "- handwritten\n- mem line",
		Digest: "- digest old",
		Notes: []Note{
			{ID: "n1", Text: "mem line", At: 10},
			{ID: "n2", Old: "old", Text: "mem line", Digest: true, At: 20},
		},
	}

	// 1. TidyMemory only absorbs non-Digest notes, never Note.Digest.
	hw, memNotes := p.TidyMemory()
	if hw != "- handwritten" {
		t.Fatalf("handwritten = %q", hw)
	}
	if len(memNotes) != 1 || memNotes[0].ID != "n1" {
		t.Fatalf("TidyMemory should only return non-digest notes, got %+v", memNotes)
	}

	// 2. Edit Digest line -> sets TidyDue, puts old line in Dropped; ApplyTidy does not bring old line back.
	p.TidyDue = 0
	if _, err := p.MemoryEdit("digest old", "digest edited"); err != nil {
		t.Fatalf("MemoryEdit digest: %v", err)
	}
	if p.TidyDue == 0 {
		t.Fatal("MemoryEdit should set TidyDue")
	}
	start := p
	applied := p.ApplyTidy(start, Tidy{
		At:    p.TidyDue + 100,
		After: "- digest old\n- digest edited\n- fresh line",
	})
	if !applied {
		t.Fatal("ApplyTidy returned false")
	}
	if strings.Contains(p.Digest, "- digest old") {
		t.Fatalf("ApplyTidy brought back dropped digest line: %q", p.Digest)
	}
	if !strings.Contains(p.Digest, "- digest edited") || !strings.Contains(p.Digest, "- fresh line") {
		t.Fatalf("unexpected Digest after ApplyTidy: %q", p.Digest)
	}

	// 3. UndoTidy refuses if Digest was edited afterwards, and succeeds if Forget restores Digest.
	p2 := Project{
		ID:     "p2",
		Name:   "proj2",
		Root:   "/tmp/p2",
		Memory: "- m1",
		Notes:  []Note{{ID: "m1", Text: "m1", At: 1}},
	}
	s2 := p2
	if !p2.ApplyTidy(s2, Tidy{ID: "t1", At: 10, After: "- d1", Absorbed: p2.Notes}) {
		t.Fatal("ApplyTidy p2 failed")
	}
	dNote, err := p2.MemoryEdit("d1", "d2")
	if err != nil {
		t.Fatalf("MemoryEdit d1: %v", err)
	}
	if err := p2.UndoTidy("t1"); err == nil {
		t.Fatal("UndoTidy should refuse when Digest was edited after tidy")
	}
	if err := p2.Forget(dNote.ID); err != nil {
		t.Fatalf("Forget digest edit: %v", err)
	}
	if err := p2.UndoTidy("t1"); err != nil {
		t.Fatalf("UndoTidy after Forget should succeed, got: %v", err)
	}
	if !strings.Contains(p2.Memory, "- m1") || p2.Digest != "" {
		t.Fatalf("unexpected state after UndoTidy: memory=%q digest=%q", p2.Memory, p2.Digest)
	}
}
