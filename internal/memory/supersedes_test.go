package memory_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// upsertSuperseding calls Upsert with Supersedes set on UpsertOpts via
// reflection, so this file COMPILES against today's production code (whose
// UpsertOpts has no Supersedes field yet) and fails at RUNTIME — with a clear
// message naming the missing field — instead of failing the build. Once
// UpsertOpts.Supersedes ships, a follow-up may simplify every call site to a
// plain memory.UpsertOpts{Supersedes: ...} literal and delete this helper.
// Mirrors the reflection helpers in archive_test.go (archivedAt,
// supersededByField) established for the same reason.
func upsertSuperseding(t *testing.T, s *memory.Store, topicKey, content, author string, supersedes []string) (memory.Observation, error) {
	t.Helper()
	opts := memory.UpsertOpts{Author: author}
	v := reflect.ValueOf(&opts).Elem()
	f := v.FieldByName("Supersedes")
	if !f.IsValid() {
		t.Fatalf("memory.UpsertOpts has no Supersedes field yet (want []string)")
		return memory.Observation{}, nil // unreachable; t.Fatalf stops the test
	}
	if f.Kind() != reflect.Slice || f.Type().Elem().Kind() != reflect.String {
		t.Fatalf("memory.UpsertOpts.Supersedes is %s, want []string", f.Type())
		return memory.Observation{}, nil
	}
	f.Set(reflect.ValueOf(supersedes))
	return s.Upsert(topicKey, content, opts)
}

// mustObservation fetches the single live observation at topicKey (project
// scope) via ByTopicKey, failing the test if it is missing or ambiguous.
func mustObservation(t *testing.T, s *memory.Store, topicKey string) memory.Observation {
	t.Helper()
	got, err := s.ByTopicKey(topicKey)
	if err != nil {
		t.Fatalf("ByTopicKey(%q): %v", topicKey, err)
	}
	if len(got) != 1 {
		t.Fatalf("ByTopicKey(%q) returned %d rows, want 1", topicKey, len(got))
	}
	return got[0]
}

// @s1
// Saving a note with supersedes writes one "supersedes" relation edge per
// victim, from the new note's observation ID to each victim's observation ID
// — the house edge shape used by mem_relate (see relations.go's Relate).
func TestUpsert_SupersedesWritesOneEdgePerVictim(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert("decision/cache-v1-followup", "followup body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	victim1 := mustObservation(t, s, "decision/cache-v1")
	victim2 := mustObservation(t, s, "decision/cache-v1-followup")

	newNote, err := upsertSuperseding(t, s, "decision/cache-v2", "v2 body", "ana",
		[]string{"decision/cache-v1", "decision/cache-v1-followup"})
	if err != nil {
		t.Fatalf("Upsert with Supersedes: %v", err)
	}

	edges, err := s.RelationsFrom([]string{newNote.ID})
	if err != nil {
		t.Fatalf("RelationsFrom: %v", err)
	}
	want := map[string]bool{victim1.ID: true, victim2.ID: true}
	got := map[string]bool{}
	for _, e := range edges {
		if e.Type != "supersedes" {
			t.Errorf("relation type = %q, want supersedes", e.Type)
			continue
		}
		got[e.ToID] = true
	}
	if len(got) != 2 || !got[victim1.ID] || !got[victim2.ID] {
		t.Errorf("supersedes edges to = %v, want exactly %v", got, want)
	}
}

// @s2
// A victim authored by the same author as the new note is auto-archived:
// superseded_by names the new note's topic key and the victim's revision is
// bumped so the archive propagates (Archive's own contract, reused here).
func TestUpsert_SupersedesAutoArchivesOwnVictim(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	before := mustObservation(t, s, "decision/cache-v1")

	if _, err := upsertSuperseding(t, s, "decision/cache-v2", "v2 body", "ana", []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("Upsert with Supersedes: %v", err)
	}

	after := mustObservation(t, s, "decision/cache-v1")
	if after.ArchivedAt.IsZero() {
		t.Error("victim authored by the caller was not auto-archived")
	}
	if after.SupersededBy != "decision/cache-v2" {
		t.Errorf("SupersededBy = %q, want decision/cache-v2", after.SupersededBy)
	}
	if after.Revision <= before.Revision {
		t.Errorf("Revision = %d, want > %d (archive must bump revision so it propagates)", after.Revision, before.Revision)
	}
}

// @s3
// A victim authored by a different author than the caller gets the
// supersedes edge only: it must stay live. An LLM guessing a topic must
// never silence a teammate's note.
func TestUpsert_SupersedesForeignAuthorVictimStaysLive(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	victim := mustObservation(t, s, "decision/cache-v1")

	newNote, err := upsertSuperseding(t, s, "decision/cache-v2", "v2 body", "ana", []string{"decision/cache-v1"})
	if err != nil {
		t.Fatalf("Upsert with Supersedes: %v", err)
	}

	edges, err := s.RelationsFrom([]string{newNote.ID})
	if err != nil {
		t.Fatalf("RelationsFrom: %v", err)
	}
	found := false
	for _, e := range edges {
		if e.Type == "supersedes" && e.ToID == victim.ID {
			found = true
		}
	}
	if !found {
		t.Error("supersedes edge to the foreign-authored victim is missing")
	}

	after := mustObservation(t, s, "decision/cache-v1")
	if !after.ArchivedAt.IsZero() {
		t.Error("victim authored by a different author was auto-archived, want it to stay live")
	}
	if after.SupersededBy != "" {
		t.Errorf("SupersededBy = %q, want empty (foreign-authored victim must not be marked)", after.SupersededBy)
	}
}

// @s4
// One unknown victim topic aborts the whole save: no new note, zero edges,
// zero archives — the entire supersedes effect runs in one all-or-nothing
// transaction. This test asserts all three, since a partial rollback (e.g.
// edges to the known victim survive) would silently violate the contract.
func TestUpsert_SupersedesUnknownVictimAbortsEntireSave(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	victimBefore := mustObservation(t, s, "decision/cache-v1")

	_, err := upsertSuperseding(t, s, "decision/cache-v2", "v2 body", "ana",
		[]string{"decision/cache-v1", "decision/no-such-note"})
	if err == nil {
		t.Fatal("expected an error for an unknown supersedes topic")
	}
	if got := err.Error(); !strings.Contains(got, "decision/no-such-note") {
		t.Errorf("error %q does not name the unknown topic decision/no-such-note", got)
	}

	// No new note.
	gone, err := s.ByTopicKey("decision/cache-v2")
	if err != nil {
		t.Fatalf("ByTopicKey(decision/cache-v2): %v", err)
	}
	if len(gone) != 0 {
		t.Errorf("ByTopicKey(decision/cache-v2) returned %d rows, want 0 (save must have been fully rolled back)", len(gone))
	}

	// No archive on the known victim.
	victimAfter := mustObservation(t, s, "decision/cache-v1")
	if !victimAfter.ArchivedAt.IsZero() {
		t.Error("known victim was archived despite the save aborting on the unknown topic")
	}
	if victimAfter.Revision != victimBefore.Revision {
		t.Errorf("known victim revision = %d, want unchanged %d", victimAfter.Revision, victimBefore.Revision)
	}

	// No edges at all — the known victim's supersedes edge must not survive
	// either, since the transaction is all-or-nothing.
	edges, err := s.RelationsByType("supersedes")
	if err != nil {
		t.Fatalf("RelationsByType(supersedes): %v", err)
	}
	if len(edges) != 0 {
		t.Errorf("RelationsByType(supersedes) returned %d edges, want 0 after an aborted save", len(edges))
	}
}

// review-important-1 (whole-branch review, store.go:466)
// Store.Archive short-circuits on an already-archived row so a repeat call
// cannot overwrite the ORIGINAL archived_at/superseded_by or re-churn its
// revision. applySupersedesTx reaches the shared archiveTx helper directly,
// below that guard, so declaring supersedes again over an already-archived
// victim re-stamps it: archived_at moves forward, the ORIGINAL
// superseded_by attribution is lost, and the revision bumps again (which
// propagates to every teammate on the next import, churning a note nobody
// changed). The supersedes edge for the SECOND declaration is still expected
// to be written — only the archive re-stamping must be a no-op. Mirrors the
// review's probe A.
func TestUpsert_SupersedesAlreadyArchivedVictimIsNoop(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}

	if _, err := upsertSuperseding(t, s, "decision/first", "first body", "ana", []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("first supersede: %v", err)
	}
	firstArchive := mustObservation(t, s, "decision/cache-v1")
	if firstArchive.ArchivedAt.IsZero() {
		t.Fatal("precondition: victim must be archived after the first supersede")
	}
	if firstArchive.SupersededBy != "decision/first" {
		t.Fatalf("precondition: SupersededBy = %q, want decision/first", firstArchive.SupersededBy)
	}

	newNote2, err := upsertSuperseding(t, s, "decision/second", "second body", "ana", []string{"decision/cache-v1"})
	if err != nil {
		t.Fatalf("second supersede (of an already-archived victim): %v", err)
	}

	after := mustObservation(t, s, "decision/cache-v1")
	if !after.ArchivedAt.Equal(firstArchive.ArchivedAt) {
		t.Errorf("re-superseding an already-archived victim must preserve the original archived_at: got %v, want %v", after.ArchivedAt, firstArchive.ArchivedAt)
	}
	if after.SupersededBy != firstArchive.SupersededBy {
		t.Errorf("re-superseding an already-archived victim must preserve the original superseded_by: got %q, want %q", after.SupersededBy, firstArchive.SupersededBy)
	}
	if after.Revision != firstArchive.Revision {
		t.Errorf("re-superseding an already-archived victim must not bump revision again: got %d, want %d", after.Revision, firstArchive.Revision)
	}

	// The edge for the second supersedes declaration should still be
	// written — only the archive re-stamping is a no-op.
	edges, err := s.RelationsFrom([]string{newNote2.ID})
	if err != nil {
		t.Fatalf("RelationsFrom: %v", err)
	}
	foundEdge := false
	for _, e := range edges {
		if e.Type == "supersedes" && e.ToID == after.ID {
			foundEdge = true
		}
	}
	if !foundEdge {
		t.Error("supersedes edge from the second superseding note to the already-archived victim is missing")
	}
}
