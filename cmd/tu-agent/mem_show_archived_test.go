package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// RED-phase hardening pins for review findings against the recall-demotion
// feature: mem_show (MCP) and `memory show` (CLI) both route through
// showObservations + formatObservations, which has no notion of archive
// state at all — so a reader who follows mem_search's payload-cap pointer
// ("full body capped — see mem_show <topic>") to an archived note sees it
// rendered exactly like a live one. Also pins the dangling-marker edge case
// (empty superseded_by) against mem_search, the one surface that already has
// SOME marking logic today. Does not touch mem_search_demotion_mcp_test.go,
// memory_show_test.go, or memory_show_mcp_test.go — new file only; reuses
// memSearchInputWithIncludeArchived, defined in
// mem_search_demotion_mcp_test.go (same package), rather than redeclaring it.

// @s-revise-5
// mem_show must render an archived note marked with its supersession
// target — today handleMemShow renders it exactly like a live note.
func TestHandleMemShow_ArchivedNoteRendersMarked(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "cache v1 body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemShow(context.Background(), nil, memShowMCPInput{Topic: "decision/cache-v1"})
	if err != nil {
		t.Fatalf("handleMemShow: %v", err)
	}
	if !strings.Contains(out.Result, "⚠ archived, superseded by decision/cache-v2") {
		t.Errorf("mem_show must render an archived note marked with its supersession target, got:\n%s", out.Result)
	}
}

// @s-revise-5
// `memory show` (CLI) shares showObservations/formatObservations with
// mem_show, so it has the identical gap — pinned separately since it is a
// distinct entry point a reviewer could otherwise assume was fixed alongside
// the MCP surface.
func TestMemoryShowCLI_ArchivedNoteRendersMarked(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/cache-v1", "cache v1 body")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-v1", "project", "", "decision/cache-v2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	memoryShowCmd.SetOut(&buf)
	if err := memoryShowCmd.RunE(memoryShowCmd, []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("memory show: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "⚠ archived, superseded by decision/cache-v2") {
		t.Errorf("memory show must render an archived note marked with its supersession target, got:\n%s", out)
	}
}

// @s-revise-6
// An archived note with an EMPTY superseded_by (the contractual state for
// unresolved import attribution, spec.md's "attribution omitted") must
// render bare "⚠ archived" — today formatSearchResults unconditionally
// appends ", superseded by %s", producing a dangling "⚠ archived, superseded
// by " with nothing after it when SupersededBy is "".
func TestHandleMemSearch_ArchivedNoteWithEmptySupersededByRendersBare(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "cache v1 body", memory.UpsertOpts{Author: "me@x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Archive("decision/cache-v1", "project", "", ""); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	in := memSearchInputWithIncludeArchived(t, "cache")
	_, out, err := handleMemSearch(context.Background(), nil, in)
	if err != nil {
		t.Fatalf("handleMemSearch: %v", err)
	}
	if !strings.Contains(out.Result, "⚠ archived") {
		t.Fatalf("archived note must still render a marker, got:\n%s", out.Result)
	}
	if strings.Contains(out.Result, "superseded by") {
		t.Errorf("an archived note with no recorded supersession target must render bare \"⚠ archived\", not a dangling \"superseded by\", got:\n%s", out.Result)
	}
}
