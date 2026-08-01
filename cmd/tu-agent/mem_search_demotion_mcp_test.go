package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// memSearchInputWithIncludeArchived builds a memSearchMCPInput with
// IncludeArchived set via reflection, so this file COMPILES against today's
// production code (whose memSearchMCPInput has no IncludeArchived field yet)
// and fails at RUNTIME — with a clear message naming the missing field —
// instead of failing the build. Mirrors mem_save_supersedes_mcp_test.go's
// memSaveInputWithSupersedes helper, established for the same reason.
func memSearchInputWithIncludeArchived(t *testing.T, query string) memSearchMCPInput {
	t.Helper()
	in := memSearchMCPInput{Query: query}
	v := reflect.ValueOf(&in).Elem()
	f := v.FieldByName("IncludeArchived")
	if !f.IsValid() {
		t.Fatalf("memSearchMCPInput has no IncludeArchived field yet (want bool, json:\"include_archived\")")
		return in // unreachable; t.Fatalf stops the test
	}
	if f.Kind() != reflect.Bool {
		t.Fatalf("memSearchMCPInput.IncludeArchived is %s, want bool", f.Type())
		return in
	}
	f.SetBool(true)
	return in
}

// @s1
// mem_search returns every match today, archived or not, and never mentions
// hiding anything (handleMemSearch has no notion of archive state). This pins
// the default: archived matches must drop out of the rendered result, and
// their absence must be disclosed with the exact line spec.md prescribes —
// "N archived matches hidden (--include-archived)" — only when something was
// actually hidden.
func TestHandleMemSearch_HidesArchivedAndAnnouncesCount(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"decision/cache-live-1", "gotcha/cache-live-2", "testing/cache-live-3"} {
		if _, err := ms.Upsert(topic, "cache warm strategy body", memory.UpsertOpts{Author: "me@x"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, topic := range []string{"decision/cache-old-1", "decision/cache-old-2"} {
		if _, err := ms.Upsert(topic, "cache eviction legacy body", memory.UpsertOpts{Author: "me@x"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ms.Archive(topic, "project", "", "decision/cache-live-1"); err != nil {
			t.Fatalf("Archive(%s): %v", topic, err)
		}
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemSearch(context.Background(), nil, memSearchMCPInput{Query: "cache"})
	if err != nil {
		t.Fatalf("handleMemSearch: %v", err)
	}
	for _, archivedTopic := range []string{"decision/cache-old-1", "decision/cache-old-2"} {
		if strings.Contains(out.Result, archivedTopic) {
			t.Errorf("mem_search must hide archived note %q by default, got:\n%s", archivedTopic, out.Result)
		}
	}
	for _, liveTopic := range []string{"decision/cache-live-1", "gotcha/cache-live-2", "testing/cache-live-3"} {
		if !strings.Contains(out.Result, liveTopic) {
			t.Errorf("mem_search must still return live note %q, got:\n%s", liveTopic, out.Result)
		}
	}
	if !strings.Contains(out.Result, "2 archived matches hidden (--include-archived)") {
		t.Errorf("expected the hidden-matches disclosure line, got:\n%s", out.Result)
	}
}

// @s1
// TestHandleMemSearch_NoHiddenLineWhenNothingArchived guards the negative case
// named in spec.md: "when nothing hidden, NO line". A query that matches only
// live notes must not print the disclosure at all.
func TestHandleMemSearch_NoHiddenLineWhenNothingArchived(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/warm-only", "cache warm strategy only", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-old-1", "cache eviction legacy body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-old-1", "project", "", "decision/cache-live-1"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemSearch(context.Background(), nil, memSearchMCPInput{Query: "warm"})
	if err != nil {
		t.Fatalf("handleMemSearch: %v", err)
	}
	if strings.Contains(out.Result, "archived matches hidden") {
		t.Errorf("query matched no archived note — must not print the hidden-matches line, got:\n%s", out.Result)
	}
}

// @s2
// mem_recent returns the most recently updated observations today regardless
// of archive state (handleMemRecent calls Store.Recent, unfiltered). Archive
// bumps updated_at, so the archived note would otherwise still sort first;
// this pins that it must drop out of the window by default, with the same
// disclosure line mem_search uses.
func TestHandleMemRecent_ExcludesArchivedAndAnnouncesCount(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/base-a", "unrelated note a", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/base-b", "unrelated note b", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "cache v1 body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemRecent(context.Background(), nil, memRecentMCPInput{N: 5})
	if err != nil {
		t.Fatalf("handleMemRecent: %v", err)
	}
	if strings.Contains(out.Result, "decision/cache-v1") {
		t.Errorf("mem_recent must exclude the archived note by default, got:\n%s", out.Result)
	}
	if !strings.Contains(out.Result, "1 archived matches hidden (--include-archived)") {
		t.Errorf("expected the hidden-matches disclosure line, got:\n%s", out.Result)
	}
}

// @s4
// With archived notes included, mem_search must render the archived note
// marked with its supersession target — never as a plain, indistinguishable
// entry — so a reader asking for --include-archived can tell a live note from
// a demoted one at a glance.
func TestHandleMemSearch_IncludeArchivedRendersMarked(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "cache v1 body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	in := memSearchInputWithIncludeArchived(t, "cache")
	_, out, err := handleMemSearch(context.Background(), nil, in)
	if err != nil {
		t.Fatalf("handleMemSearch: %v", err)
	}
	if !strings.Contains(out.Result, "decision/cache-v1") {
		t.Fatalf("include_archived must still return the archived note, got:\n%s", out.Result)
	}
	if !strings.Contains(out.Result, "⚠ archived, superseded by decision/cache-v2") {
		t.Errorf("archived note must render marked with its supersession target, got:\n%s", out.Result)
	}
}

// @s5
// mem_search's payload cap: full bodies for the top 5 results only, headers
// (topic, date, first line) plus a mem_show pointer for the rest. Asserted BY
// SHAPE — counting how many results carry a full body vs. a header-only
// line — rather than pinning which specific note lands 6th, because bm25
// ranking order is not guaranteed stable across near-identical fixture notes.
func TestHandleMemSearch_PayloadCapsBodyAtFiveResults(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	const n = 6
	for i := 1; i <= n; i++ {
		topic := fmt.Sprintf("decision/cache-note-%d", i)
		content := fmt.Sprintf("cache headline %d\nline two detail unique tail %d for payload cap boundary", i, i)
		if _, err := ms.Upsert(topic, content, memory.UpsertOpts{Author: "me@x"}); err != nil {
			t.Fatalf("Upsert(%s): %v", topic, err)
		}
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemSearch(context.Background(), nil, memSearchMCPInput{Query: "cache"})
	if err != nil {
		t.Fatalf("handleMemSearch: %v", err)
	}

	headlines := strings.Count(out.Result, "cache headline")
	if headlines != n {
		t.Errorf("want all %d results represented at least by a headline/first line, got %d in:\n%s", n, headlines, out.Result)
	}
	fullBodies := strings.Count(out.Result, "line two detail")
	if fullBodies != 5 {
		t.Errorf("want exactly 5 results with a full body (results 1-5), got %d in:\n%s", fullBodies, out.Result)
	}
	pointers := strings.Count(out.Result, "mem_show")
	if pointers != 1 {
		t.Errorf("want exactly 1 mem_show pointer (for the capped 6th result), got %d in:\n%s", pointers, out.Result)
	}
}
