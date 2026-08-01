package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readPluginSkillMD is the shared file-read helper for the supersedes-prose
// pin. It mirrors design_skill_test.go's readDesignSkillMD: two levels up
// from cmd/tu-agent to the repo root, then into plugin/skills/<name>.
// Fatalf here is the honest-red signal until the named SKILL.md exists.
func readPluginSkillMD(t *testing.T, skillName string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "plugin", "skills", skillName, "SKILL.md"))
	if err != nil {
		t.Fatalf("read %s SKILL.md: %v", skillName, err)
	}
	return string(raw)
}

// @s1 — the crystallize, design, and tdd skill prompts mention the
// supersedes parameter of mem_save, so agents declare supersession
// structurally instead of writing "SUPERSEDE X, Y, Z" in note prose.
// Both substrings are required: "supersedes" alone is already satisfied by
// unrelated prose in crystallize/SKILL.md (manual note-conflict resolution),
// so pairing it with "mem_save" pins the parameter mention specifically.
func TestSkillPromptsMentionSupersedesParameter(t *testing.T) {
	for _, skillName := range []string{"crystallize", "design", "tdd"} {
		s := strings.ToLower(readPluginSkillMD(t, skillName))
		if !strings.Contains(s, "supersedes") {
			t.Errorf("%s SKILL.md does not mention the supersedes parameter of mem_save", skillName)
		}
		if !strings.Contains(s, "mem_save") {
			t.Errorf("%s SKILL.md does not mention mem_save", skillName)
		}
	}
}
