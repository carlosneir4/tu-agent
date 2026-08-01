package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readHowToTestSkill(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", "how-to-test", "SKILL.md"))
	if err != nil {
		t.Fatalf("read how-to-test SKILL.md: %v", err)
	}
	return string(raw)
}

func TestHowToTestPluginSkillWellFormed(t *testing.T) {
	s := readHowToTestSkill(t)
	if !strings.HasPrefix(s, "---\n") {
		t.Error("SKILL.md must open with YAML frontmatter on line 1")
	}
	if !strings.Contains(s, "name: how-to-test") {
		t.Error("missing `name: how-to-test` frontmatter")
	}
	if !strings.Contains(s, "description:") {
		t.Error("missing description frontmatter")
	}
}

// TestHowToTestPluginSkillAudienceLaw pins the iron law: every row must be
// executable by a tester with no code access, in observable do/see terms.
func TestHowToTestPluginSkillAudienceLaw(t *testing.T) {
	s := readHowToTestSkill(t)
	for _, want := range []string{
		"no access to\nthe code",
		"never internal symbols",
		"Expected differences",
		"do not report as bugs",
		"Coverage gaps",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("SKILL.md missing %q", want)
		}
	}
}

// TestHowToTestPluginSkillAnchorsAndRecipe pins the tu-agent integration: cases
// derive from spec/diff/graph/memory evidence, and the per-repo QA recipe is
// discovered once then persisted as a testing note.
func TestHowToTestPluginSkillAnchorsAndRecipe(t *testing.T) {
	s := readHowToTestSkill(t)
	for _, want := range []string{
		"get_impact",
		"mem_search",
		"testing/qa-recipe",
		".tu-agent/tdd/",
		"mem_save",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("SKILL.md missing %q", want)
		}
	}
}
