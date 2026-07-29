package memory

import (
	"path/filepath"
	"testing"
)

func openByTopicStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// A note is addressable by its topic key alone: a caller that read the key off a
// search line has no scope or project to supply.
func TestByTopicKeyReturnsFullContent(t *testing.T) {
	s := openByTopicStore(t)
	body := "line one\nline two\nline three — well past the 80-char preview the search line prints"
	if _, err := s.Upsert("decision/some-topic", body, UpsertOpts{Type: "decision"}); err != nil {
		t.Fatal(err)
	}

	got, err := s.ByTopicKey("decision/some-topic")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("ByTopicKey returned %d observations, want 1", len(got))
	}
	if got[0].Content != body {
		t.Errorf("Content = %q, want the full untruncated body %q", got[0].Content, body)
	}
	if got[0].Type != "decision" {
		t.Errorf("Type = %q, want decision", got[0].Type)
	}
}

// The same topic key may exist in both scopes; show must surface both rather
// than silently picking one.
func TestByTopicKeyReturnsEveryScope(t *testing.T) {
	s := openByTopicStore(t)
	if _, err := s.Upsert("gotcha/dup", "project body", UpsertOpts{Scope: "project"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert("gotcha/dup", "personal body", UpsertOpts{Scope: "personal"}); err != nil {
		t.Fatal(err)
	}

	got, err := s.ByTopicKey("gotcha/dup")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("ByTopicKey returned %d observations, want 2 (one per scope)", len(got))
	}
	// Deterministic order so CLI output is stable: scope ascending.
	if got[0].Scope != "personal" || got[1].Scope != "project" {
		t.Errorf("scopes = %q,%q, want personal,project", got[0].Scope, got[1].Scope)
	}
}

func TestByTopicKeyUnknownReturnsEmpty(t *testing.T) {
	s := openByTopicStore(t)
	got, err := s.ByTopicKey("nope/missing")
	if err != nil {
		t.Fatalf("unknown key must not error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ByTopicKey returned %d observations, want 0", len(got))
	}
}

// A soft-deleted note is gone from search; show must agree.
func TestByTopicKeySkipsDeleted(t *testing.T) {
	s := openByTopicStore(t)
	if _, err := s.Upsert("decision/dropped", "body", UpsertOpts{Scope: "project"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Delete("decision/dropped", "project", ""); err != nil || !ok {
		t.Fatalf("Delete ok=%v err=%v", ok, err)
	}

	got, err := s.ByTopicKey("decision/dropped")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("ByTopicKey returned %d observations for a deleted note, want 0", len(got))
	}
}

func TestByTopicKeyEmptyKeyErrors(t *testing.T) {
	s := openByTopicStore(t)
	if _, err := s.ByTopicKey(""); err == nil {
		t.Fatal("ByTopicKey(\"\") must error")
	}
}
