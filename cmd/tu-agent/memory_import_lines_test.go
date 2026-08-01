package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// Both tests below pin that ImportResult.Lines (internal/memory/sync.go) is
// not just computed but actually SURFACED to a human: the CLI's `memory
// import` and the MCP mem_import tool must each print it. Without this pin, a
// production change that stops printing res.Lines (while still computing it
// correctly) would pass every internal/memory test yet silently hide the
// archive-visibility guarantee from every real caller.
//
// Both set up the same fixture: a local store already holds a live note
// authored "ana"; a teammate's chunk carries the SAME note (same sync_id),
// already archived, at a higher revision and the same author, so the import
// author gate (applyIncomingArchive) applies the archive and increments
// ArchivedByAuthor["ana"] — which importSummaryLines renders as "archived 1
// notes (author: ana)".

func plantAnaArchivedChunk(t *testing.T, root string) {
	t.Helper()
	s, err := memory.Open(memoryDBPath(root))
	if err != nil {
		t.Fatal(err)
	}
	live, err := s.Upsert("decision/cache-v1", "cache v1 body", memory.UpsertOpts{Author: "ana", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	rec := memory.ChunkRecord{
		SyncID: live.SyncID, TopicKey: "decision/cache-v1", Scope: "project",
		Title: "decision/cache-v1", Content: "cache v1 body", Type: "decision",
		Author:     "ana",
		Revision:   live.Revision + 1,
		CreatedAt:  live.CreatedAt.Format(time.RFC3339Nano),
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		ArchivedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, _, err := memory.WriteChunk(memoryChunksDir(root), "ana", []memory.ChunkRecord{rec}); err != nil {
		t.Fatal(err)
	}
}

// TestMemoryImportCLIPrintsSummaryLines pins the CLI surface: `tu-agent
// memory import` must print ImportResult.Lines, not just the
// inserted/updated/unchanged counts.
func TestMemoryImportCLIPrintsSummaryLines(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	plantAnaArchivedChunk(t, ".")

	memImportQuiet = false
	t.Cleanup(func() { memImportQuiet = false })
	var out bytes.Buffer
	memoryImportCmd.SetOut(&out)
	t.Cleanup(func() { memoryImportCmd.SetOut(nil) })
	if err := memoryImportCmd.RunE(memoryImportCmd, nil); err != nil {
		t.Fatalf("memory import: %v", err)
	}

	const want = "archived 1 notes (author: ana)"
	if got := out.String(); !strings.Contains(got, want) {
		t.Fatalf("memory import stdout = %q, want it to contain %q", got, want)
	}
}

// TestHandleMemImportMCPIncludesSummaryLines pins the MCP surface:
// handleMemImport's returned Result must include the same summary line as
// the CLI, not just the inserted/updated/unchanged counts.
func TestHandleMemImportMCPIncludesSummaryLines(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	plantAnaArchivedChunk(t, ".")

	_, out, err := handleMemImport(context.Background(), nil, memImportMCPInput{})
	if err != nil {
		t.Fatalf("handleMemImport: %v", err)
	}

	const want = "archived 1 notes (author: ana)"
	if !strings.Contains(out.Result, want) {
		t.Fatalf("handleMemImport result = %q, want it to contain %q", out.Result, want)
	}
}
