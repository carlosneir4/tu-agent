package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s3
// `memory list` prints every non-deleted observation today, archived or not
// (memoryListCmd.RunE calls Store.List, which applies no archive filter yet).
// This pins the recall-demotion default at the CLI surface: the archived note
// must drop out of the listing, and its absence must be disclosed with the
// same "N archived matches hidden (--include-archived)" line the MCP surfaces
// use (see cmd/tu-agent/mem_search_demotion_mcp_test.go).
func TestMemoryListCLI_ExcludesArchivedByDefault(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/live-note", "still relevant")
	runMemorySave(t, "decision/old-cache", "outdated cache policy")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/old-cache", "project", "", "decision/new-cache"); err != nil {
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
	if strings.Contains(out, "decision/old-cache") {
		t.Errorf("archived note must be hidden from default `memory list`, got:\n%s", out)
	}
	if !strings.Contains(out, "decision/live-note") {
		t.Errorf("live note missing from `memory list` output:\n%s", out)
	}
	if !strings.Contains(out, "1 archived matches hidden (--include-archived)") {
		t.Errorf("expected the hidden-matches disclosure line, got:\n%s", out)
	}
}

// @s3
// TestMemoryListCLI_NoHiddenLineWhenNothingArchived guards the negative case
// named in spec.md: "when nothing hidden, NO line" — a store with only live
// notes must not print the disclosure at all, or a user would see a
// meaningless "0 archived matches hidden" on every ordinary run.
func TestMemoryListCLI_NoHiddenLineWhenNothingArchived(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/live-note", "still relevant")

	var buf bytes.Buffer
	memoryListCmd.SetOut(&buf)
	if err := memoryListCmd.RunE(memoryListCmd, nil); err != nil {
		t.Fatalf("memory list: %v", err)
	}
	if out := buf.String(); strings.Contains(out, "archived matches hidden") {
		t.Errorf("no archived notes exist — must not print the hidden-matches line, got:\n%s", out)
	}
}
