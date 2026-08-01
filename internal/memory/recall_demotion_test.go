package memory_test

import (
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// mustUpsert saves topic/content and fails the test on error. Author is fixed
// across these tests: none of the recall-demotion scenarios exercise the
// supersedes author gate, only whether an already-archived note stays out of
// default recall.
func mustUpsert(t *testing.T, s *memory.Store, topic, content string) memory.Observation {
	t.Helper()
	obs, err := s.Upsert(topic, content, memory.UpsertOpts{Author: "me@x"})
	if err != nil {
		t.Fatalf("Upsert(%s): %v", topic, err)
	}
	return obs
}

// mustArchive archives topic and fails the test on error.
func mustArchive(t *testing.T, s *memory.Store, topic, supersededBy string) {
	t.Helper()
	if _, err := s.Archive(topic, "project", "", supersededBy); err != nil {
		t.Fatalf("Archive(%s): %v", topic, err)
	}
}

func containsTopic(obs []memory.Observation, topic string) bool {
	for _, o := range obs {
		if o.TopicKey == topic {
			return true
		}
	}
	return false
}

// @s1
// Search is called with its EXISTING signature (no new parameter) — today it
// has no notion of archive state at all, so an archived note matching the
// query comes back exactly like a live one. This pins the new default: once
// recall demotion ships, Search must drop archived matches from its result
// set without any caller opt-in.
func TestSearch_ExcludesArchivedByDefault(t *testing.T) {
	s := openTestStore(t)
	mustUpsert(t, s, "decision/cache-live-1", "cache warm strategy one")
	mustUpsert(t, s, "gotcha/cache-live-2", "cache warm strategy two")
	mustUpsert(t, s, "testing/cache-live-3", "cache warm strategy three")
	mustUpsert(t, s, "decision/cache-old-1", "cache eviction legacy one")
	mustUpsert(t, s, "decision/cache-old-2", "cache eviction legacy two")
	mustArchive(t, s, "decision/cache-old-1", "decision/cache-live-1")
	mustArchive(t, s, "decision/cache-old-2", "decision/cache-live-1")

	obs, _, err := s.Search("cache", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, archivedTopic := range []string{"decision/cache-old-1", "decision/cache-old-2"} {
		if containsTopic(obs, archivedTopic) {
			t.Errorf("Search must exclude archived note %q by default, got %d results: %+v", archivedTopic, len(obs), obs)
		}
	}
	for _, liveTopic := range []string{"decision/cache-live-1", "gotcha/cache-live-2", "testing/cache-live-3"} {
		if !containsTopic(obs, liveTopic) {
			t.Errorf("Search must still return live note %q, got %d results", liveTopic, len(obs))
		}
	}
	if len(obs) != 3 {
		t.Errorf("Search(\"cache\") = %d results, want 3 live-only", len(obs))
	}
}

// @s2
// Recent's default n includes an archived note today, since nothing filters
// archive state. This pins that a demoted note must not appear in the
// chronological recall window by default, even when it is the most recently
// updated observation (Archive bumps updated_at, so it would otherwise sort
// first).
func TestRecent_ExcludesArchivedByDefault(t *testing.T) {
	s := openTestStore(t)
	mustUpsert(t, s, "decision/base-a", "unrelated note a")
	mustUpsert(t, s, "decision/base-b", "unrelated note b")
	mustUpsert(t, s, "decision/cache-v1", "cache v1 body")
	mustArchive(t, s, "decision/cache-v1", "decision/cache-v2")

	obs, err := s.Recent(5)
	if err != nil {
		t.Fatal(err)
	}
	if containsTopic(obs, "decision/cache-v1") {
		t.Errorf("Recent must exclude the archived note decision/cache-v1 by default, got: %+v", obs)
	}
}

// @s3
// List is the primitive behind `memory list` (CLI), `mem_clusters`, and
// crystallize's widen-net — filtering archived notes out of it here is what
// lets clustering exclude them "for free" (see internal/crystallize's
// archived_exclusion_test.go). Today List applies no such filter.
func TestList_ExcludesArchivedByDefault(t *testing.T) {
	s := openTestStore(t)
	mustUpsert(t, s, "decision/live-note", "still relevant")
	mustUpsert(t, s, "decision/old-cache", "outdated cache policy")
	mustArchive(t, s, "decision/old-cache", "decision/new-cache")

	obs, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if containsTopic(obs, "decision/old-cache") {
		t.Errorf("List must exclude the archived note decision/old-cache by default, got: %+v", obs)
	}
	if !containsTopic(obs, "decision/live-note") {
		t.Errorf("List must still return the live note, got: %+v", obs)
	}
	if len(obs) != 1 {
		t.Errorf("List() = %d results, want 1 live-only", len(obs))
	}
}

// searchIncludeArchived is the additive Search variant this feature adds: a
// same-name method with one more parameter (every type in its signature
// already exists — string, int, bool, memory.Observation — only the method
// itself is new), which returns every match, live and archived, for the
// surfaces that render archived notes on request (mem_search
// --include-archived). Asserted via interface satisfaction rather than
// called directly, so this file compiles against today's Store (whose Search
// takes no such parameter) and fails at RUNTIME — naming the missing method —
// instead of failing the build. Mirrors archive_test.go's archiver pattern.
type searchIncludeArchived interface {
	SearchIncludeArchived(query, typeFilter string, limit int) ([]memory.Observation, int, error)
}

// searchAllObs asserts s implements searchIncludeArchived and calls it,
// Fatal-ing with a descriptive message if the method does not exist yet.
func searchAllObs(t *testing.T, s *memory.Store, query, typeFilter string, limit int) ([]memory.Observation, int) {
	t.Helper()
	a, ok := any(s).(searchIncludeArchived)
	if !ok {
		t.Fatalf("Store does not implement SearchIncludeArchived(query, typeFilter string, limit int) ([]Observation, int, error) — needed so mem_search --include-archived can surface archived notes")
		return nil, 0 // unreachable; t.Fatalf stops the test
	}
	obs, total, err := a.SearchIncludeArchived(query, typeFilter, limit)
	if err != nil {
		t.Fatalf("SearchIncludeArchived: %v", err)
	}
	return obs, total
}

// @s4
// The archived-included view must still carry ArchivedAt/SupersededBy on the
// returned observation — the marker text ("⚠ archived, superseded by
// <topic>") that mem_search renders under --include-archived is built from
// exactly these two fields (see cmd/tu-agent/mem_search_demotion_mcp_test.go
// for the rendered-text pin at the MCP seam).
func TestSearchIncludeArchived_ReturnsArchivedNoteWithState(t *testing.T) {
	s := openTestStore(t)
	mustUpsert(t, s, "decision/cache-v1", "cache v1 body")
	mustArchive(t, s, "decision/cache-v1", "decision/cache-v2")

	obs, _ := searchAllObs(t, s, "cache", "", 20)
	var found *memory.Observation
	for i := range obs {
		if obs[i].TopicKey == "decision/cache-v1" {
			found = &obs[i]
		}
	}
	if found == nil {
		t.Fatalf("SearchIncludeArchived must still surface the archived note, got: %+v", obs)
	}
	if found.ArchivedAt.IsZero() {
		t.Error("archived note lost ArchivedAt when returned by SearchIncludeArchived")
	}
	if found.SupersededBy != "decision/cache-v2" {
		t.Errorf("SupersededBy = %q, want decision/cache-v2", found.SupersededBy)
	}
}
