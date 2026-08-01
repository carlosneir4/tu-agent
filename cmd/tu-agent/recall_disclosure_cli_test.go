package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// RED-phase hardening pins for review findings against the recall-demotion
// feature: `memory list`'s early "no observations stored" return trips
// before the hidden-count disclosure when EVERY note is archived, and
// `memory search` (unlike `memory list` and mem_search) never got the
// hidden-count disclosure or an --include-archived flag at all. Does not
// touch memory_list_demotion_test.go or memory_test.go — new file only.

// @s-revise-3
// A store containing ONLY archived notes must still disclose the hidden
// count — today memoryListCmd returns early on len(obs)==0 (obs comes from
// the now-archived-excluding List()) before it ever computes ArchivedHidden,
// so the disclosure line is silently skipped and the wrong "no observations
// stored" message is shown instead.
func TestMemoryListCLI_OnlyArchivedNotesStillDisclosesHiddenCount(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/only-archived", "will be archived")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/only-archived", "project", "", "decision/only-archived-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	memoryListCmd.SetOut(&buf)
	if err := memoryListCmd.RunE(memoryListCmd, nil); err != nil {
		t.Fatalf("memory list: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "no observations stored") {
		t.Errorf("a store with only archived notes must NOT print \"no observations stored\" — it must still disclose the hidden count, got:\n%s", out)
	}
	if !strings.Contains(out, "1 archived matches hidden (--include-archived)") {
		t.Errorf("expected the hidden-matches disclosure line even when every note is archived, got:\n%s", out)
	}
}

// @s-revise-4
// `memory search` excludes archived notes (Store.Search already does, by
// default) but never discloses how many it hid — unlike `memory list` and
// mem_search, which both print "N archived matches hidden
// (--include-archived)". A silent exclusion is exactly the failure mode
// recall demotion exists to avoid.
func TestMemorySearchCLI_HidesArchivedAndAnnouncesCount(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/cache-live", "cache warm strategy")
	runMemorySave(t, "decision/cache-old", "cache eviction legacy")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-old", "project", "", "decision/cache-live"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	memorySearchCmd.SetOut(&buf)
	if err := memorySearchCmd.RunE(memorySearchCmd, []string{"cache"}); err != nil {
		t.Fatalf("memory search: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "decision/cache-old") {
		t.Errorf("memory search must hide the archived note by default, got:\n%s", out)
	}
	if !strings.Contains(out, "1 archived matches hidden (--include-archived)") {
		t.Errorf("memory search must disclose the hidden archived count, like memory list and mem_search do, got:\n%s", out)
	}
}

// @s-revise-4
// `memory search` must accept a real --include-archived flag (spec.md §3:
// "N archived matches hidden (--include-archived)" names the flag literally)
// that renders the archived note marked with its supersession target —
// today the flag does not exist at all.
func TestMemorySearchCLI_IncludeArchivedFlagRendersMarked(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/cache-old", "cache eviction legacy")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-old", "project", "", "decision/cache-new"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	if err := memorySearchCmd.Flags().Set("include-archived", "true"); err != nil {
		t.Fatalf("memory search must accept a real --include-archived flag: %v", err)
	}
	t.Cleanup(func() { _ = memorySearchCmd.Flags().Set("include-archived", "false") })

	var buf bytes.Buffer
	memorySearchCmd.SetOut(&buf)
	if err := memorySearchCmd.RunE(memorySearchCmd, []string{"cache"}); err != nil {
		t.Fatalf("memory search: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "decision/cache-old") {
		t.Fatalf("--include-archived must still return the archived note, got:\n%s", out)
	}
	if !strings.Contains(out, "⚠ archived, superseded by decision/cache-new") {
		t.Errorf("archived note must render marked under --include-archived, got:\n%s", out)
	}
}

// @s-revise-4
// `memory list` must accept the same --include-archived flag (spec.md §3
// mandates it on the CLI surfaces) and render the archived note marked —
// today the flag does not exist on memoryListCmd either.
func TestMemoryListCLI_IncludeArchivedFlagRendersMarked(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/cache-old", "cache eviction legacy")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-old", "project", "", "decision/cache-new"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	if err := memoryListCmd.Flags().Set("include-archived", "true"); err != nil {
		t.Fatalf("memory list must accept a real --include-archived flag: %v", err)
	}
	t.Cleanup(func() { _ = memoryListCmd.Flags().Set("include-archived", "false") })

	var buf bytes.Buffer
	memoryListCmd.SetOut(&buf)
	if err := memoryListCmd.RunE(memoryListCmd, nil); err != nil {
		t.Fatalf("memory list: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "decision/cache-old") {
		t.Fatalf("--include-archived must still list the archived note, got:\n%s", out)
	}
	if !strings.Contains(out, "⚠ archived, superseded by decision/cache-new") {
		t.Errorf("archived note must render marked under --include-archived, got:\n%s", out)
	}
}
