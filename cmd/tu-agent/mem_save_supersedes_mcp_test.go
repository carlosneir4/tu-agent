package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// memSaveInputWithSupersedes builds a memSaveMCPInput with Supersedes set via
// reflection, so this file COMPILES against today's production code (whose
// memSaveMCPInput has no Supersedes field yet) and fails at RUNTIME — with a
// clear message naming the missing field — instead of failing the build.
// Mirrors internal/memory/supersedes_test.go's upsertSuperseding helper,
// established for the same reason.
func memSaveInputWithSupersedes(t *testing.T, topic, content string, supersedes []string) memSaveMCPInput {
	t.Helper()
	in := memSaveMCPInput{Topic: topic, Content: content}
	v := reflect.ValueOf(&in).Elem()
	f := v.FieldByName("Supersedes")
	if !f.IsValid() {
		t.Fatalf("memSaveMCPInput has no Supersedes field yet (want []string)")
		return in // unreachable; t.Fatalf stops the test
	}
	if f.Kind() != reflect.Slice || f.Type().Elem().Kind() != reflect.String {
		t.Fatalf("memSaveMCPInput.Supersedes is %s, want []string", f.Type())
		return in
	}
	f.Set(reflect.ValueOf(supersedes))
	return in
}

// @s5
// mem_save (MCP) accepts supersedes with the same semantics as the CLI/store
// path: a victim authored by the local author is auto-archived with
// superseded_by naming the new note. Uses runGitIn (memory_sync_test.go) to
// give gitAuthor() — the author handleMemSave stamps on every save — a
// deterministic value, independent of the host machine's global git config.
func TestHandleMemSave_SupersedesArchivesOwnVictimLikeCLI(t *testing.T) {
	dir := t.TempDir()
	runGitIn(t, dir, "init")
	runGitIn(t, dir, "config", "user.email", "tester@example.com")
	runGitIn(t, dir, "config", "user.name", "Tester")
	t.Chdir(dir)

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{
		Author: gitAuthor(), Type: "decision",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	in := memSaveInputWithSupersedes(t, "decision/cache-v2", "v2 body", []string{"decision/cache-v1"})
	if _, _, err := handleMemSave(context.Background(), nil, in); err != nil {
		t.Fatalf("handleMemSave with Supersedes: %v", err)
	}

	ms2, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms2.Close()

	victims, err := ms2.ByTopicKey("decision/cache-v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(victims) != 1 {
		t.Fatalf("ByTopicKey(decision/cache-v1) returned %d rows, want 1", len(victims))
	}
	victim := victims[0]
	if victim.ArchivedAt.IsZero() {
		t.Error("mem_save with supersedes did not archive the caller-authored victim")
	}
	if victim.SupersededBy != "decision/cache-v2" {
		t.Errorf("SupersededBy = %q, want decision/cache-v2", victim.SupersededBy)
	}
}
