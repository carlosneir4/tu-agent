package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCrystallizePluginSkillProposesCuratedName pins @s1: the save step must
// propose the cluster label as the default skill name and let the user
// curate it, rather than silently using the label as the name.
func TestCrystallizePluginSkillProposesCuratedName(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", "crystallize", "SKILL.md"))
	if err != nil {
		t.Fatalf("read crystallize SKILL.md: %v", err)
	}
	s := string(raw)
	for _, want := range []string{"propose the cluster label", "curate the name"} {
		if !strings.Contains(s, want) {
			t.Errorf("SKILL.md missing curated-name anchor %q", want)
		}
	}
}

// TestCrystallizePluginSkillSaveIncludesCuratedName pins @s2: the described
// crystallize_save call must pass `name` alongside `label` and `body`, so the
// curated name actually reaches the binary instead of being discarded.
func TestCrystallizePluginSkillSaveIncludesCuratedName(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", "crystallize", "SKILL.md"))
	if err != nil {
		t.Fatalf("read crystallize SKILL.md: %v", err)
	}
	s := string(raw)
	i := strings.Index(s, "**Save.**")
	if i < 0 {
		t.Fatal(`SKILL.md missing the "Save." step`)
	}
	saveStep := s[i:]
	for _, want := range []string{"`name`", "`label`", "`body`"} {
		if !strings.Contains(saveStep, want) {
			t.Errorf("save step missing %q describing the crystallize_save arguments", want)
		}
	}
}

// TestCrystallizePluginSkillFrontmatterNameNotPinnedToLabel pins @s3: the
// generate step must stop pinning frontmatter `name:` to the cluster label —
// the binary now rewrites frontmatter name to the curated name, so the
// instruction to the model must describe name: as the chosen skill name.
func TestCrystallizePluginSkillFrontmatterNameNotPinnedToLabel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", "crystallize", "SKILL.md"))
	if err != nil {
		t.Fatalf("read crystallize SKILL.md: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "`name:` = the cluster label") {
		t.Error("frontmatter step still pins `name:` to the cluster label; it must describe name: as the chosen skill name instead")
	}
	if !strings.Contains(s, "chosen skill name") {
		t.Error(`SKILL.md missing anchor "chosen skill name" describing frontmatter name: as the curated name, not the cluster label`)
	}
}
