package main

// RED-phase tests for sub-feature 4 of the curated-skill-name work: save-time
// collision guards for saveCrystallizedSkill (memory_crystallize.go).
// Spec: .tu-agent/tdd/crystallize-curated-skill-name/spec.md
// Feature: .tu-agent/tdd/crystallize-curated-skill-name/features/save-collision-guards.feature
//
// seedCluster (crystallize_gen_test.go) seeds a 3-note "checkout" cluster;
// memCrystallizeMin=3 lets that cluster clear the detection threshold.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/crystallize"
	"github.com/carlosneir4/tu-agent/internal/memory"
)

// seedSkillRecord upserts a bare skill record at topic "skill/<name>" whose
// provenance marker carries label, so a test can plant a pre-existing record
// without going through a full crystallize save. Returns the exact content
// stored, for later byte-identity comparison.
func seedSkillRecord(t *testing.T, name, label, body string) string {
	t.Helper()
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	content := crystallize.ProvenanceLine(label, nil) + "\n" + body
	if _, err := ms.Upsert("skill/"+name, content, memory.UpsertOpts{Type: "skill"}); err != nil {
		t.Fatal(err)
	}
	return content
}

// recordContent looks up a stored observation's content by exact topic key.
func recordContent(t *testing.T, topic string) (string, bool) {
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
			return o.Content, true
		}
	}
	return "", false
}

// @s1: a curated name already owned by a record of a DIFFERENT cluster is
// refused, and the error names both the requested name and the owning
// cluster/label.
func TestSaveCrystallizedSkill_RefusesDifferentClusterOwner(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "shared-name", "billing", "original billing skill content")

	_, err := saveCrystallizedSkill("checkout", "shared-name", "---\nname: checkout\n---\nbody", 0)
	if err == nil {
		t.Fatal("expected saveCrystallizedSkill to refuse a name owned by a different cluster")
	}
	if !strings.Contains(err.Error(), "shared-name") {
		t.Errorf("error should name the requested name %q; got: %v", "shared-name", err)
	}
	if !strings.Contains(err.Error(), "billing") {
		t.Errorf("error should name the owning cluster/label %q; got: %v", "billing", err)
	}
}

// @s2: that refusal leaves the existing record's content byte-identical.
func TestSaveCrystallizedSkill_DifferentClusterOwnerRefusalWritesNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	original := seedSkillRecord(t, "shared-name", "billing", "original billing skill content")

	if _, err := saveCrystallizedSkill("checkout", "shared-name", "---\nname: checkout\n---\nbody", 0); err == nil {
		t.Fatal("expected saveCrystallizedSkill to refuse a name owned by a different cluster")
	}

	got, found := recordContent(t, "skill/shared-name")
	if !found {
		t.Fatal("expected skill/shared-name record to still exist")
	}
	if got != original {
		t.Errorf("skill/shared-name content changed by a refused save:\noriginal: %q\ngot:      %q", original, got)
	}
}

// @s3: two records carrying the same cluster label (drifted duplicates) are
// refused, and the error names both record topics.
func TestSaveCrystallizedSkill_RefusesDuplicateLabelRecords(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)
	seedSkillRecord(t, "mock", "checkout", "mock skill content")
	seedSkillRecord(t, "mock-old", "checkout", "mock-old skill content")

	_, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)
	if err == nil {
		t.Fatal("expected saveCrystallizedSkill to refuse drifted duplicate-label records")
	}
	if !strings.Contains(err.Error(), "skill/mock") {
		t.Errorf("error should name topic %q; got: %v", "skill/mock", err)
	}
	if !strings.Contains(err.Error(), "skill/mock-old") {
		t.Errorf("error should name topic %q; got: %v", "skill/mock-old", err)
	}
}

// @s4: a hand-written skill at the curated name is refused, keeps its bytes,
// and the refusal error names the CURATED NAME -- the identity that actually
// collided -- not the cluster label. The quoted-form check discriminates
// from today's message, which quotes the label ("checkout") while the
// curated name only appears unquoted, embedded inside the file path.
func TestSaveCrystallizedSkill_RefusesHandWrittenCollisionByCuratedName(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	handWritten := filepath.Join(generatedSkillsDir(repoRoot()), "checkout-standards", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(handWritten), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	original := []byte("# Checkout Standards\n\nHand-written; do not overwrite.\n")
	if err := os.WriteFile(handWritten, original, 0o644); err != nil {
		t.Fatalf("write hand-written skill: %v", err)
	}

	_, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)
	if err == nil {
		t.Fatal("expected saveCrystallizedSkill to refuse a hand-written-skill collision")
	}
	if wantQuoted := fmt.Sprintf("%q", "checkout-standards"); !strings.Contains(err.Error(), wantQuoted) {
		t.Errorf("error should name the curated name %s (not just the cluster label); got: %v", wantQuoted, err)
	}

	got, err := os.ReadFile(handWritten)
	if err != nil {
		t.Fatalf("read hand-written skill: %v", err)
	}
	if string(got) != string(original) {
		t.Errorf("hand-written skill bytes changed by a refused save:\noriginal: %q\ngot:      %q", original, got)
	}
}

// @s5: an invalid curated name is refused BEFORE any store or filesystem
// write.
func TestSaveCrystallizedSkill_RefusesInvalidNameBeforeAnyWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	const invalid = "Checkout Standards"
	_, err := saveCrystallizedSkill("checkout", invalid, "---\nname: checkout\n---\nbody", 0)
	if err == nil {
		t.Error("expected saveCrystallizedSkill to refuse an invalid curated name")
	} else {
		msg := strings.ToLower(err.Error())
		if !strings.Contains(msg, "kebab") && !strings.Contains(msg, "invalid") {
			t.Errorf("error should mention name validity (kebab/invalid); got: %v", err)
		}
	}

	if _, found := recordContent(t, "skill/"+invalid); found {
		t.Errorf("expected no skill/%s record after an invalid-name refusal", invalid)
	}

	if _, statErr := os.Stat(filepath.Join(generatedSkillsDir(repoRoot()), invalid)); !os.IsNotExist(statErr) {
		t.Errorf("expected no folder created for an invalid curated name, stat err: %v", statErr)
	}
}
