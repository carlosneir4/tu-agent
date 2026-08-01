package main

// RED-phase tests for sub-feature 2 of the curated-skill-name work: carrying
// an optional curated name from both surfaces (CLI, MCP) into the one shared
// writer, saveCrystallizedSkill (memory_crystallize.go).
// Spec: .tu-agent/tdd/crystallize-curated-skill-name/spec.md
// Feature: .tu-agent/tdd/crystallize-curated-skill-name/features/curated-name-threading.feature
//
// seedCluster (crystallize_gen_test.go) seeds a 3-note "checkout" cluster;
// memCrystallizeMin=3 lets that cluster clear the detection threshold.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/crystallize"
	"github.com/carlosneir4/tu-agent/internal/frontmatter"
	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s1: omitting the curated name (empty string) must reproduce today's
// record topic and materialized file path exactly.
func TestSaveCrystallizedSkill_OmittedNameKeepsCurrentBehavior(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	path, err := saveCrystallizedSkill("checkout", "", "---\nname: checkout\n---\nbody", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}
	wantPath := filepath.Join(generatedSkillsDir(repoRoot()), "checkout", "SKILL.md")
	if path != wantPath {
		t.Errorf("path = %q, want %q", path, wantPath)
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
	found := false
	for _, o := range obs {
		if o.TopicKey == crystallize.SkillTopic("checkout") && o.Type == "skill" {
			found = true
		}
	}
	if !found {
		t.Error("expected a record at skill/checkout")
	}
}

// @s2: a curated name governs both the record topic and the materialized
// folder.
func TestSaveCrystallizedSkill_CuratedNameGovernsTopicAndFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}
	wantPath := filepath.Join(generatedSkillsDir(repoRoot()), "checkout-standards", "SKILL.md")
	if path != wantPath {
		t.Errorf("path = %q, want %q", path, wantPath)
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
	found := false
	for _, o := range obs {
		if o.TopicKey == "skill/checkout-standards" && o.Type == "skill" {
			found = true
		}
	}
	if !found {
		t.Error("expected a record at skill/checkout-standards")
	}
}

// @s3: the materialized frontmatter "name:" field carries the curated name,
// not the cluster label.
func TestSaveCrystallizedSkill_FrontmatterNameCarriesCuratedName(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: something-else\n---\nbody", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read materialized: %v", err)
	}
	fm, _, ok := frontmatter.Split(string(got))
	if !ok {
		t.Fatalf("materialized SKILL.md has no parseable leading frontmatter block:\n%s", got)
	}
	if !strings.Contains(fm, "name: checkout-standards") {
		t.Errorf("frontmatter should contain %q, got frontmatter block:\n%s", "name: checkout-standards", fm)
	}
}

// @s4: the provenance marker still carries the cluster label, even when a
// curated name is supplied — label and name diverge only in the frontmatter.
func TestSaveCrystallizedSkill_MarkerKeepsClusterLabel(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	path, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0)
	if err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read materialized: %v", err)
	}
	if !strings.Contains(string(got), "label=checkout") {
		t.Errorf("materialized marker missing %q:\n%s", "label=checkout", got)
	}
}

// @s5: the crystallize_save MCP handler forwards its optional name to the
// shared writer, so the stored record ends up under the curated name.
func TestHandleCrystallizeSave_ForwardsOptionalName(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5 })
	memCrystallizeMin = 3
	seedCluster(t)

	_, out, err := handleCrystallizeSave(context.Background(), nil,
		crystallizeSaveMCPInput{Label: "checkout", Name: "checkout-standards", Body: "---\nname: checkout\n---\nbody"})
	if err != nil {
		t.Fatalf("handleCrystallizeSave: %v", err)
	}
	if !strings.Contains(out.Result, "checkout-standards") {
		t.Errorf("expected the curated name in the result, got: %q", out.Result)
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
	found := false
	for _, o := range obs {
		if o.TopicKey == "skill/checkout-standards" && o.Type == "skill" {
			found = true
		}
	}
	if !found {
		t.Error("expected a record at skill/checkout-standards")
	}
}

// @s6: the memory crystallize command registers a --name string flag.
func TestMemoryCrystallizeCmd_HasNameFlag(t *testing.T) {
	f := memoryCrystallizeCmd.Flags().Lookup("name")
	if f == nil {
		t.Fatal("expected memory crystallize to register a --name flag")
	}
	if f.Value.Type() != "string" {
		t.Errorf("--name flag type = %q, want %q", f.Value.Type(), "string")
	}
}

// @s7: a cluster saved under a curated name still lists as current, not
// stale — the list command joins cluster status through the record's bound
// label (crystallize.RecordLabel), never through the record's topic name, so
// a curated name must not break that join.
func TestMemoryCrystallizeList_CuratedNameStillCurrent(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(func() { memCrystallizeMin = 5; memoryCrystallizeCmd.SetOut(nil) })
	memCrystallizeMin = 3
	seedCluster(t)

	if _, err := saveCrystallizedSkill("checkout", "checkout-standards", "---\nname: checkout\n---\nbody", 0); err != nil {
		t.Fatalf("saveCrystallizedSkill: %v", err)
	}

	var buf bytes.Buffer
	memoryCrystallizeCmd.SetOut(&buf)
	if err := memoryCrystallizeCmd.RunE(memoryCrystallizeCmd, nil); err != nil {
		t.Fatalf("memory crystallize list: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "[skill] [3 notes] checkout") {
		t.Errorf("expected the checkout cluster to list as current ([skill]), got:\n%s", out)
	}
	if strings.Contains(out, "[stale]") {
		t.Errorf("checkout cluster should not list as stale, got:\n%s", out)
	}
}
