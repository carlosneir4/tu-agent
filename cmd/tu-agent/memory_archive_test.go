package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// resetArchiveFlags resets the "memory archive" command's flags to their
// declared defaults before each test that drives it directly through RunE —
// the flag-bound package vars a real implementation defines are process-wide,
// so an earlier test's cmd.Flags().Set call would otherwise leak into a
// later one. A missing flag is left alone (Lookup returns nil): every real
// call site here first goes through findMemorySubcommand, which already
// Fatals with a clear message when the "archive" subcommand itself does not
// exist yet, so a nil flag lookup for scope/superseded-by is simply not
// reached until the command — and presumably its flags — exist.
func resetArchiveFlags(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	if f := cmd.Flags().Lookup("scope"); f != nil {
		_ = cmd.Flags().Set("scope", f.DefValue)
	}
	if f := cmd.Flags().Lookup("superseded-by"); f != nil {
		_ = cmd.Flags().Set("superseded-by", "")
	}
}

// archive-surface CLI (@archive-1)
// `memory archive` must be reachable as a subcommand, not just an idea —
// same lookup-by-name pattern as TestMemoryShowIsRegistered /
// TestMemoryDoctor's findMemorySubcommand (memory_doctor_test.go, same
// package).
func TestMemoryArchive_CLI_IsRegistered(t *testing.T) {
	findMemorySubcommand(t, "archive")
}

// archive-surface CLI (@archive-1)
// `memory archive <topic>` archives the local note end-to-end through the
// existing Store.Archive (feature 1): archived_at gets stamped and the
// revision bumps. The confirmation surface Carlos approved (the judge's "no
// button" finding) is the whole point of this command, so the output must
// name the topic it just confirmed — pinned loosely with Contains, not a
// golden string, matching how sibling memory commands (rescope, delete)
// phrase their own one-line confirmations.
func TestMemoryArchive_CLI_ArchivesNoteEndToEnd(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	pre, err := ms.Upsert("decision/cache-strategy", "body", memory.UpsertOpts{Author: "bruno", Type: "decision"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	if err := cmd.RunE(cmd, []string{"decision/cache-strategy"}); err != nil {
		t.Fatalf("memory archive decision/cache-strategy: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "decision/cache-strategy") {
		t.Errorf("memory archive output should confirm the archived topic, got: %q", out)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	got, err := ms2.ByTopicKey("decision/cache-strategy")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("ByTopicKey returned %d rows, want 1", len(got))
	}
	if got[0].ArchivedAt.IsZero() {
		t.Error("memory archive did not stamp archived_at")
	}
	if got[0].Revision <= pre.Revision {
		t.Errorf("memory archive did not bump the revision: got %d, want > %d", got[0].Revision, pre.Revision)
	}
}

// archive-surface CLI (@archive-1)
// The optional --superseded-by flag sets the superseding attribution, the
// same attribution Store.Archive's supersededBy parameter carries.
func TestMemoryArchive_CLI_SupersededByFlagSetsAttribution(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	if err := cmd.Flags().Set("superseded-by", "decision/cache-v2"); err != nil {
		t.Fatalf("memory archive has no --superseded-by flag yet: %v", err)
	}
	if err := cmd.RunE(cmd, []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("memory archive --superseded-by decision/cache-v2 decision/cache-v1: %v", err)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	got, err := ms2.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("--superseded-by decision/cache-v2 did not set SupersededBy, got %+v", got)
	}
}

// archive-surface CLI (@archive-1)
// Archiving a gotcha must still succeed (archive-demote, never destroy — the
// same contract Store.Archive itself pins in internal/memory/archive_test.go)
// through this new confirmation surface, not just through the lower-level
// store API.
func TestMemoryArchive_CLI_GotchaStillSucceeds(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("gotcha/flaky-timeformat", "sqlite string-compares timestamps", memory.UpsertOpts{
		Author: "bruno", Type: "gotcha",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	if err := cmd.RunE(cmd, []string{"gotcha/flaky-timeformat"}); err != nil {
		t.Fatalf("archiving a gotcha must succeed (archive-demote, never destroy), got error: %v", err)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	got, err := ms2.ByTopicKey("gotcha/flaky-timeformat")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ArchivedAt.IsZero() {
		t.Errorf("gotcha was not archived despite the command succeeding, got %+v", got)
	}
}

// archive-surface guard (@archive-3)
// Archiving a nonexistent topic must error cleanly, naming the topic — the
// same wording Store.Archive itself produces ("topic %q not found",
// internal/memory/store.go), surfaced through this new command rather than
// swallowed or turned into a silent no-op.
func TestMemoryArchive_CLI_NonexistentTopicErrors(t *testing.T) {
	t.Chdir(t.TempDir())

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	const missing = "decision/does-not-exist"
	err := cmd.RunE(cmd, []string{missing})
	if err == nil {
		t.Fatal("memory archive on a nonexistent topic should return an error, got nil")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error should name the missing topic %q, got: %v", missing, err)
	}
}

// archive-surface scope (@archive-4)
// The house pattern for a single-target mutation command (memory delete)
// exposes one --scope flag with a fixed default; the two-scope command
// (memory rescope) additionally needs --from-scope because it moves between
// scopes. Archive, like delete, addresses exactly one (topicKey, scope)
// row, so it must mirror delete's --scope default EXACTLY, not
// independently invent one (read memory_crud.go/memory.go's
// memoryDeleteCmd flag registration for the sibling being mirrored here).
func TestMemoryArchive_CLI_ScopeFlagDefaultMatchesDeleteSibling(t *testing.T) {
	deleteFlag := memoryDeleteCmd.Flags().Lookup("scope")
	if deleteFlag == nil {
		t.Fatal("precondition: memory delete has no --scope flag to mirror")
	}

	archiveCmd := findMemorySubcommand(t, "archive")
	archiveFlag := archiveCmd.Flags().Lookup("scope")
	if archiveFlag == nil {
		t.Fatal("memory archive has no --scope flag yet")
	}
	if archiveFlag.DefValue != deleteFlag.DefValue {
		t.Errorf("memory archive --scope default = %q, want %q (mirroring memory delete, the sibling single-target mutation command)",
			archiveFlag.DefValue, deleteFlag.DefValue)
	}
}

// archive-surface scope (@archive-4)
// Behavioral counterpart of the flag-default pin above: the same topic key
// can legitimately live in both project and personal scope at once
// (ByTopicKey's own doc comment). A bare `memory archive <topic>` (no
// --scope override) must resolve to the SAME scope memory delete defaults
// to, and must never touch the other scope's row under the same key.
func TestMemoryArchive_CLI_DefaultScopeTargetsProjectNotPersonal(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-strategy", "project body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "project",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-strategy", "personal body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd) // scope left at its declared default, mirroring memory delete's
	if err := cmd.RunE(cmd, []string{"decision/cache-strategy"}); err != nil {
		t.Fatalf("memory archive: %v", err)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	rows, err := ms2.ByTopicKey("decision/cache-strategy")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("precondition: want 2 rows (project + personal) for the shared topic key, got %d: %+v", len(rows), rows)
	}
	for _, r := range rows {
		switch r.Scope {
		case "project":
			if r.ArchivedAt.IsZero() {
				t.Error("default-scope archive should target the project-scope note (mirroring memory delete's own default), but it stayed live")
			}
		case "personal":
			if !r.ArchivedAt.IsZero() {
				t.Error("default-scope archive must not touch the personal-scope note under the same topic key")
			}
		default:
			t.Errorf("unexpected scope %q on a seeded row", r.Scope)
		}
	}
}

// archive-surface MCP (@archive-2)
// mem_archive must be reachable as an MCP tool, named for consistency with
// the mem_* family (mem_save, mem_search, mem_recent, mem_relate, ...) —
// same servedToolNames lookup-by-name house pattern as
// TestMCP_DoctorToolRegistered (mem_doctor_mcp_test.go).
func TestMCP_ArchiveToolRegistered(t *testing.T) {
	t.Chdir(t.TempDir())
	if !servedToolNames(t)["mem_archive"] {
		t.Fatal("newMCPServer does not serve mem_archive")
	}
}

// archive-surface MCP (@archive-2)
// mem_archive must archive end-to-end with the same topic + optional
// superseded_by semantics as the CLI.
func TestMCP_ArchiveArchivesNoteEndToEnd(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	clientT, serverT := mcp.NewInMemoryTransports()
	srv := newMCPServer()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	out := callTool(t, session, "mem_archive", map[string]any{
		"topic": "decision/cache-v1", "superseded_by": "decision/cache-v2",
	})
	if !strings.Contains(out, "decision/cache-v1") {
		t.Errorf("mem_archive output should confirm the archived topic, got: %q", out)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	got, err := ms2.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ArchivedAt.IsZero() {
		t.Fatalf("mem_archive did not archive the note, got %+v", got)
	}
	if got[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("mem_archive SupersededBy = %q, want decision/cache-v2", got[0].SupersededBy)
	}
}

// archive-surface guard (@archive-3)
// The MCP surface of the nonexistent-topic guard: the SDK surfaces a
// handler-level error as a tool-error CallToolResult (IsError=true), not a
// transport error — same pattern as TestMCP_MemSearchFailureRecordsNotOK
// (mcp_telemetry_test.go).
func TestMCP_ArchiveNonexistentTopicIsToolError(t *testing.T) {
	t.Chdir(t.TempDir())

	ctx := t.Context()
	clientT, serverT := mcp.NewInMemoryTransports()
	srv := newMCPServer()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mem_archive",
		Arguments: map[string]any{"topic": "decision/does-not-exist"},
	})
	if callErr != nil {
		t.Fatalf("CallTool transport error: %v", callErr)
	}
	if res == nil || !res.IsError {
		t.Fatalf("expected a tool-error result for mem_archive on a nonexistent topic, got %+v", res)
	}
}

// @archive-scope (judge round 2, MAJOR)
// mem_archive (MCP) must accept an optional scope param, defaulting to
// "project" — the same scope resolution the CLI's --scope flag already
// pins (TestMemoryArchive_CLI_ScopeFlagDefaultMatchesDeleteSibling /
// _DefaultScopeTargetsProjectNotPersonal). The same topic key can
// legitimately live in both project and personal scope at once
// (ByTopicKey's own doc comment); today handleMemArchive hardcodes "project"
// (mcp.go), so scope=personal silently archives the WRONG (project) row —
// this fails.
func TestMCP_ArchiveScopeParamTargetsPersonalScope(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-strategy", "project body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "project",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-strategy", "personal body", memory.UpsertOpts{
		Author: "bruno", Type: "decision", Scope: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	clientT, serverT := mcp.NewInMemoryTransports()
	srv := newMCPServer()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	_ = callTool(t, session, "mem_archive", map[string]any{
		"topic": "decision/cache-strategy", "scope": "personal",
	})

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	rows, err := ms2.ByTopicKey("decision/cache-strategy")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("precondition: want 2 rows (project + personal) for the shared topic key, got %d: %+v", len(rows), rows)
	}
	for _, r := range rows {
		switch r.Scope {
		case "personal":
			if r.ArchivedAt.IsZero() {
				t.Error("mem_archive with scope=personal must archive the PERSONAL-scope note, but it stayed live")
			}
		case "project":
			if !r.ArchivedAt.IsZero() {
				t.Error("mem_archive with scope=personal must NOT touch the project-scope namesake")
			}
		default:
			t.Errorf("unexpected scope %q on a seeded row", r.Scope)
		}
	}
}

// @superseded-by-resolves (judge round 2, SHOULD)
// `memory archive T --superseded-by X` must error when X does not resolve
// to any local topic — mirroring `--supersedes`' own unknown-topic behavior
// (resolveVictimsTx in internal/memory/store.go: "unknown topic %q"),
// rather than silently storing misleading provenance a human could later
// trust as pointing somewhere real. Today Store.Archive stores
// supersededBy verbatim with no existence check, so this fails.
func TestMemoryArchive_CLI_SupersededByMustResolveOrError(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	const unresolved = "decision/does-not-exist"
	if err := cmd.Flags().Set("superseded-by", unresolved); err != nil {
		t.Fatalf("memory archive has no --superseded-by flag yet: %v", err)
	}

	err = cmd.RunE(cmd, []string{"decision/cache-v1"})
	if err == nil {
		t.Fatal("memory archive --superseded-by <unknown topic> should error, got nil")
	}
	if !strings.Contains(err.Error(), unresolved) {
		t.Errorf("error should name the unresolved --superseded-by topic %q, got: %v", unresolved, err)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()
	got, err := ms2.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].ArchivedAt.IsZero() {
		t.Errorf("archive must not apply at all when --superseded-by fails to resolve (misleading provenance), got %+v", got)
	}
}

// @rearchive-noop (judge round 2, SHOULD)
// Archiving an already-archived note must be a no-op: the original
// archived_at is preserved and the revision does not bump again. The second
// call below deliberately passes a DIFFERENT --superseded-by than the
// first, so an overwrite bug is caught, not just a revision bump. Today
// archiveTx unconditionally stamps archived_at=now, overwrites
// superseded_by, and bumps revision regardless of prior state — this fails.
func TestMemoryArchive_CLI_RearchivingIsNoop(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v3", "v3 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := findMemorySubcommand(t, "archive")
	resetArchiveFlags(t, cmd)
	if err := cmd.Flags().Set("superseded-by", "decision/cache-v2"); err != nil {
		t.Fatalf("memory archive has no --superseded-by flag yet: %v", err)
	}
	if err := cmd.RunE(cmd, []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("first memory archive: %v", err)
	}

	ms2, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	first, err := ms2.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := ms2.Close(); err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].ArchivedAt.IsZero() {
		t.Fatalf("precondition: first archive must succeed, got %+v", first)
	}
	firstArchivedAt := first[0].ArchivedAt
	firstRevision := first[0].Revision

	// Re-archive with a DIFFERENT superseded-by, so an overwrite bug shows up.
	if err := cmd.Flags().Set("superseded-by", "decision/cache-v3"); err != nil {
		t.Fatalf("memory archive has no --superseded-by flag yet: %v", err)
	}
	if err := cmd.RunE(cmd, []string{"decision/cache-v1"}); err != nil {
		t.Fatalf("re-archiving an already-archived note should be a no-op, not an error: %v", err)
	}

	ms3, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	defer ms3.Close()
	second, err := ms3.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 {
		t.Fatalf("want 1 row, got %d: %+v", len(second), second)
	}
	if !second[0].ArchivedAt.Equal(firstArchivedAt) {
		t.Errorf("re-archiving must preserve the original archived_at: got %v, want %v", second[0].ArchivedAt, firstArchivedAt)
	}
	if second[0].Revision != firstRevision {
		t.Errorf("re-archiving an already-archived note must not bump the revision (no-op): got %d, want %d", second[0].Revision, firstRevision)
	}
	if second[0].SupersededBy != "decision/cache-v2" {
		t.Errorf("re-archiving must not overwrite the original superseded_by: got %q, want %q", second[0].SupersededBy, "decision/cache-v2")
	}
}
