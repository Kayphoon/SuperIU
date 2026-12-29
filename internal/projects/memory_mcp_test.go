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
	if !slices.Equal(p.Dropped, []string{"digested one"}) {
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
