package memory_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s4
// A note whose Supersedes list names its OWN topic key must be rejected: the
// supersedes contract is about a note replacing something ELSE, and a
// self-reference can only ever be a caller mistake (an LLM echoing the topic
// it is about to write). Today's production has no self-reference guard: the
// victim lookup finds the pre-mutation row under the same topic key, so the
// save succeeds, writes a from==to "supersedes" edge to itself, and
// auto-archives the note it just wrote with superseded_by pointing at
// itself — this test pins the rejection (extends the @s4 abort contract:
// zero effects on failure) and must fail today because Upsert returns no
// error and the note ends up archived.
func TestUpsert_SelfSupersedeExistingNoteRejected(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/self-ref", "v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"}); err != nil {
		t.Fatal(err)
	}

	_, err := s.Upsert("decision/self-ref", "v2 body", memory.UpsertOpts{
		Author: "ana", Supersedes: []string{"decision/self-ref"},
	})
	if err == nil {
		t.Fatal("expected an error when a note supersedes its own topic key, got nil")
	}

	after := mustObservation(t, s, "decision/self-ref")
	if !after.ArchivedAt.IsZero() {
		t.Error("self-superseding note was archived; a rejected save must leave it live")
	}
	if after.SupersededBy != "" {
		t.Errorf("SupersededBy = %q, want empty (a rejected self-supersede must not stamp provenance)", after.SupersededBy)
	}

	edges, err := s.RelationsByType("supersedes")
	if err != nil {
		t.Fatalf("RelationsByType(supersedes): %v", err)
	}
	for _, e := range edges {
		if e.FromID == e.ToID {
			t.Errorf("found a self-edge (from == to == %q); a rejected self-supersede must create no relation at all", e.FromID)
		}
	}
	if len(edges) != 0 {
		t.Errorf("RelationsByType(supersedes) returned %d edges, want 0 after a rejected self-supersede", len(edges))
	}
}

// @s2
// Auto-archiving a caller-authored gotcha victim through the Supersedes
// write path must log the same suppression warning Store.Archive emits on
// its own call path — a trap silenced via supersedes must be exactly as
// visible as one silenced via the direct Archive call. Today the supersedes
// path stamps archive state through archiveTx directly, bypassing
// Store.Archive (the only place that logs the warning), so this test must
// fail today: nothing is logged. Follows the slog.SetDefault capture pattern
// from archive_test.go.
func TestUpsert_SupersedesArchivesGotchaVictimLogsSuppressionWarning(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("gotcha/flaky-timeformat", "sqlite string-compares timestamps", memory.UpsertOpts{
		Author: "ana", Type: "gotcha",
	}); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	if _, err := s.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Supersedes: []string{"gotcha/flaky-timeformat"},
	}); err != nil {
		t.Fatalf("Upsert with Supersedes: %v", err)
	}

	logged := strings.ToLower(logBuf.String())
	if !strings.Contains(logged, "gotcha") {
		t.Errorf("expected a warning naming the suppressed gotcha type after a supersedes auto-archive, got log output: %q", logBuf.String())
	}
}

// @s2
// Negative / type-scoping control for the pin above: auto-archiving a
// caller-authored DECISION victim through Supersedes must NOT log a
// suppression warning. This likely PASSES today, because the supersedes path
// currently logs nothing at all for any type (the defect pinned above) — the
// assertion only becomes load-bearing once the fix makes gotcha/bug-pattern
// warn via this path; without type-scoping on that fix, archiving a plain
// decision would also warn, and only this test would catch that regression.
func TestUpsert_SupersedesArchivesDecisionVictimLogsNoSuppressionWarning(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.Upsert("decision/cache-v1", "unremarkable content", memory.UpsertOpts{
		Author: "ana", Type: "decision",
	}); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	if _, err := s.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Supersedes: []string{"decision/cache-v1"},
	}); err != nil {
		t.Fatalf("Upsert with Supersedes: %v", err)
	}

	if logged := logBuf.String(); logged != "" {
		t.Errorf("archiving a plain decision via supersedes must not log a suppression warning, got: %q", logged)
	}
}
