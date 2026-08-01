package main

// RED-phase tests for sub-feature 3 of the curated-skill-name work: re-saving
// a cluster under a NEW curated name auto-migrates the existing same-label
// skill record and its materialized folder, instead of leaving a stale
// duplicate behind.
// Spec: .tu-agent/tdd/crystallize-curated-skill-name/spec.md
// Feature: .tu-agent/tdd/crystallize-curated-skill-name/features/save-auto-migration.feature
//
// seedCluster (crystallize_gen_test.go) seeds a 3-note "checkout" cluster;
// memCrystallizeMin=3 lets that cluster clear the detection threshold.
// seedSkillRecord and recordContent (crystallize_collision_guards_test.go)
// plant/read a bare skill record without a full crystallize save.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/crystallize"
	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s1: re-saving a cluster under a NEW curated name moves the existing
// same-label record instead of creating a second one: skill/<new> exists and
// skill/<old> is gone (no duplicate), and the record keeps its row id —
// Retopic is an in-place UPDATE, not a delete-and-recreate.
func TestSaveCrystallizedSkill_ReSaveUnderNewNameMigratesRecord(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")
	before := findObservation(t, "skill/checkout")

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	if _, found := recordContent(t, "skill/checkout-standards"); !found {
		t.Error("expected a migrated record at skill/checkout-standards")
	}
	if _, found := recordContent(t, "skill/checkout"); found {
		t.Error("expected skill/checkout to be gone after migration, found a duplicate")
	}
	after := findObservation(t, "skill/checkout-standards")
	if after.ID != before.ID {
		t.Errorf("id changed on migration: before=%s after=%s (Retopic must be an in-place UPDATE, not delete+recreate)", before.ID, after.ID)
	}
}

// @s2: the stale marker-managed folder at the old name is removed from disk.
func TestSaveCrystallizedSkill_MigrationRemovesStaleMarkerManagedFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	oldContent := seedSkillRecord(t, "checkout", "checkout", "old body")

	oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "SKILL.md"), []byte(oldContent), 0o644); err != nil {
		t.Fatalf("write marker-managed old folder: %v", err)
	}

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Errorf("expected %s to be removed from disk, stat err = %v", oldDir, err)
	}
}

// @s3: a hand-written folder at the old name (no crystallize marker) is left
// byte-for-byte intact — only a marker-managed folder is ever deleted.
func TestSaveCrystallizedSkill_MigrationLeavesHandWrittenOldFolderIntact(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")

	oldPath := filepath.Join(generatedSkillsDir(repoRoot()), "checkout", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(oldPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	original := []byte("# Checkout\n\nHand-written; no crystallize marker.\n")
	if err := os.WriteFile(oldPath, original, 0o644); err != nil {
		t.Fatalf("write hand-written old folder: %v", err)
	}

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	got, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatalf("expected the hand-written file to still be on disk: %v", err)
	}
	if string(got) != string(original) {
		t.Errorf("hand-written old folder bytes changed by migration:\noriginal: %q\ngot:      %q", original, got)
	}
}

// @s4: a stale folder already deleted by hand is not an error — the save
// still succeeds and writes the new folder.
func TestSaveCrystallizedSkill_MigrationSucceedsWhenOldFolderAlreadyGone(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")
	// Deliberately no folder at generatedSkillsDir/checkout: simulates a
	// stale folder already removed by hand before this save runs.

	path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: expected success when the old folder is already gone, got: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected the new folder to be written at %s: %v", path, err)
	}
}

// @s5: after a migration, `tu-agent memory materialize` (runMemoryMaterialize)
// does not resurrect the old folder — the old record is gone, so materialize
// has nothing left to render at the old name.
func TestSaveCrystallizedSkill_MaterializeDoesNotResurrectOldFolderAfterMigration(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() {
		memCrystallizeMin = 5
		memMaterializeQuiet = false
		memoryMaterializeCmd.SetOut(nil)
	})
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	if err := memoryMaterializeCmd.RunE(memoryMaterializeCmd, nil); err != nil {
		t.Fatalf("memory materialize: %v", err)
	}

	oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Errorf("materialize resurrected the migrated-away folder %s: stat err = %v", oldDir, err)
	}
	newPath := filepath.Join(generatedSkillsDir(repoRoot()), "checkout-standards", "SKILL.md")
	if _, err := os.Stat(newPath); err != nil {
		t.Errorf("expected the materialized folder at %s: %v", newPath, err)
	}
}

// @s6: re-saving with the SAME curated name is a plain in-place update — the
// record keeps its id, its revision bumps in place, there is no duplicate,
// the folder stays present, and nothing gets spuriously deleted.
func TestSaveCrystallizedSkill_SameNameIsPlainInPlaceUpdate(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout-standards", "checkout", "old body")

	before := findObservation(t, "skill/checkout-standards")

	path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nnew body", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	obs, err := ms.List()
	if err != nil {
		t.Fatal(err)
	}
	var after *memory.Observation
	count := 0
	for i := range obs {
		if obs[i].TopicKey == "skill/checkout-standards" {
			after = &obs[i]
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one skill/checkout-standards record, got %d", count)
	}
	if after.ID != before.ID {
		t.Errorf("id changed on a same-name re-save: before=%s after=%s", before.ID, after.ID)
	}
	if after.Revision <= before.Revision {
		t.Errorf("expected the revision to bump in place: before=%d after=%d", before.Revision, after.Revision)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected the folder to still be present at %s: %v", path, err)
	}
}

// @s7: a same-label record living in a non-default scope still migrates
// cleanly on a curated re-save — it must never be silently ignored (a no-op
// rename that Retopic reports as "no change" because it looked in the wrong
// scope) followed by a duplicate Upsert and a deleted live folder. Either the
// migration succeeds against the record's actual scope (exactly one record
// survives, at the new topic), or the save fails closed before any Upsert or
// folder deletion (exactly one record survives, untouched, at the old topic).
func TestSaveCrystallizedSkill_ReSaveAfterRescopeMigratesWithoutDuplicating(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")

	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	_, changed, err := ms.Rescope("skill/checkout", "project", "personal", "")
	if err != nil {
		ms.Close()
		t.Fatalf("Rescope: %v", err)
	}
	if !changed {
		ms.Close()
		t.Fatal("expected Rescope to move skill/checkout from project to personal scope")
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, saveErr := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)

	count := countSkillRecordsForLabel(t, "checkout")
	if saveErr != nil {
		if count != 1 {
			t.Fatalf("save failed closed (%v) but left %d records for label %q, want exactly 1 untouched", saveErr, count, "checkout")
		}
		return
	}
	if count != 1 {
		t.Fatalf("expected exactly one skill record for cluster %q after migration, got %d", "checkout", count)
	}
	if _, found := recordContent(t, "skill/checkout-standards"); !found {
		t.Error("expected the migrated record at skill/checkout-standards")
	}
}

// @s8: bundled sibling files (e.g. references/notes.md) next to a
// marker-managed old SKILL.md are the user's content. A curated re-save must
// carry them to the new folder or leave them in place at the old one — never
// destroy them.
func TestSaveCrystallizedSkill_MigrationPreservesBundledSiblingFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	oldContent := seedSkillRecord(t, "checkout", "checkout", "old body")

	oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
	if err := os.MkdirAll(filepath.Join(oldDir, "references"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "SKILL.md"), []byte(oldContent), 0o644); err != nil {
		t.Fatalf("write marker-managed old folder: %v", err)
	}
	sibling := []byte("hand-written notes\n")
	if err := os.WriteFile(filepath.Join(oldDir, "references", "notes.md"), sibling, 0o644); err != nil {
		t.Fatalf("write sibling file: %v", err)
	}

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	newSibling := filepath.Join(generatedSkillsDir(repoRoot()), "checkout-standards", "references", "notes.md")
	oldSibling := filepath.Join(oldDir, "references", "notes.md")
	_, newErr := os.Stat(newSibling)
	_, oldErr := os.Stat(oldSibling)
	if newErr != nil && oldErr != nil {
		t.Errorf("expected references/notes.md to survive the migration, found neither at %s (new) nor %s (old)", newSibling, oldSibling)
	}
}

// @s9: an old folder whose SKILL.md exists but is empty (no provenance
// marker to parse) must fail the delete gate. The gate is the crystallize
// marker check (folder "mine to delete"), not MaterializeDecision (folder
// "safe to write into") — an empty file is deliberately permissive for the
// latter but must never authorize the former.
func TestSaveCrystallizedSkill_EmptyOldSkillMdFailsDeleteGate(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "checkout", "checkout", "old body")

	oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	oldPath := filepath.Join(oldDir, "SKILL.md")
	if err := os.WriteFile(oldPath, []byte{}, 0o644); err != nil {
		t.Fatalf("write empty old SKILL.md: %v", err)
	}

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	if _, err := os.Stat(oldPath); err != nil {
		t.Errorf("expected the old folder to be left untouched (an empty SKILL.md must fail the delete gate): stat err = %v", err)
	}
}

// @s10: when the rename target already exists on disk (a marker-managed
// folder pre-occupies the curated name), migration falls back to a narrow
// delete of the old folder instead of a rename: only SKILL.md is removed,
// and the directory itself only when that leaves it empty — a bundled
// sibling file blocks the directory removal and survives in place. Either
// way the new folder ends up holding the freshly written SKILL.md.
func TestSaveCrystallizedSkill_NarrowDeleteFallbackWhenTargetOccupied(t *testing.T) {
	seedOccupiedTarget := func(t *testing.T) {
		t.Helper()
		newDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout-standards")
		if err := os.MkdirAll(newDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		occupant := crystallize.ProvenanceLine("checkout-standards", nil) + "\npre-existing occupant\n"
		if err := os.WriteFile(filepath.Join(newDir, "SKILL.md"), []byte(occupant), 0o644); err != nil {
			t.Fatalf("write occupied target SKILL.md: %v", err)
		}
	}

	t.Run("old_dir_empty_after_delete_is_removed", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Cleanup(func() { memCrystallizeMin = 5 })
		memCrystallizeMin = 3
		seedCluster(t)
		oldContent := seedSkillRecord(t, "checkout", "checkout", "old body")

		oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
		if err := os.MkdirAll(oldDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(oldDir, "SKILL.md"), []byte(oldContent), 0o644); err != nil {
			t.Fatalf("write marker-managed old folder: %v", err)
		}
		seedOccupiedTarget(t)

		path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nfresh body", 0)
		if err != nil {
			t.Fatalf("saveCrystallizedSkill: %v", err)
		}

		if _, err := os.Stat(filepath.Join(oldDir, "SKILL.md")); !os.IsNotExist(err) {
			t.Errorf("expected the old SKILL.md to be removed, stat err = %v", err)
		}
		if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
			t.Errorf("expected the now-empty old directory %s to be removed, stat err = %v", oldDir, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("expected the new folder to hold the freshly written SKILL.md: %v", err)
		}
		if !strings.Contains(string(got), "fresh body") {
			t.Errorf("expected the new folder's SKILL.md to hold the freshly written content, got %q", got)
		}
	})

	t.Run("sibling_file_blocks_removal_and_survives", func(t *testing.T) {
		t.Chdir(t.TempDir())
		t.Cleanup(func() { memCrystallizeMin = 5 })
		memCrystallizeMin = 3
		seedCluster(t)
		oldContent := seedSkillRecord(t, "checkout", "checkout", "old body")

		oldDir := filepath.Join(generatedSkillsDir(repoRoot()), "checkout")
		if err := os.MkdirAll(filepath.Join(oldDir, "references"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(oldDir, "SKILL.md"), []byte(oldContent), 0o644); err != nil {
			t.Fatalf("write marker-managed old folder: %v", err)
		}
		sibling := []byte("hand-written notes\n")
		siblingPath := filepath.Join(oldDir, "references", "notes.md")
		if err := os.WriteFile(siblingPath, sibling, 0o644); err != nil {
			t.Fatalf("write sibling file: %v", err)
		}
		seedOccupiedTarget(t)

		path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nfresh body", 0)
		if err != nil {
			t.Fatalf("saveCrystallizedSkill: %v", err)
		}

		if _, err := os.Stat(filepath.Join(oldDir, "SKILL.md")); !os.IsNotExist(err) {
			t.Errorf("expected the old SKILL.md to be removed, stat err = %v", err)
		}
		got, err := os.ReadFile(siblingPath)
		if err != nil {
			t.Fatalf("expected the sibling file to survive in place: %v", err)
		}
		if string(got) != string(sibling) {
			t.Errorf("sibling file bytes changed: original %q, got %q", sibling, got)
		}
		if _, err := os.Stat(oldDir); err != nil {
			t.Errorf("expected the old directory to remain on disk (non-empty): %v", err)
		}
		freshGot, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("expected the new folder to hold the freshly written SKILL.md: %v", err)
		}
		if !strings.Contains(string(freshGot), "fresh body") {
			t.Errorf("expected the new folder's SKILL.md to hold the freshly written content, got %q", freshGot)
		}
	})
}

// countSkillRecordsForLabel counts the non-deleted skill records across all
// scopes whose bound provenance label equals label.
func countSkillRecordsForLabel(t *testing.T, label string) int {
	t.Helper()
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	obs, err := ms.List()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, o := range obs {
		if o.Type == "skill" && crystallize.RecordLabel(o) == label {
			count++
		}
	}
	return count
}

// findObservation looks up a stored observation by exact topic key, failing
// the test if it is not found.
func findObservation(t *testing.T, topic string) memory.Observation {
	t.Helper()
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	obs, err := ms.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range obs {
		if o.TopicKey == topic {
			return o
		}
	}
	t.Fatalf("expected a record at topic %q", topic)
	return memory.Observation{}
}
