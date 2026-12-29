package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/carlosneir4/tu-agent/internal/usage"
)

func usageLine(id, model string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-01-02T10:00:00Z","attributionSkill":"tdd","message":{"id":%q,"model":%q,"usage":{"input_tokens":1000000,"output_tokens":0}}}`+"\n", id, model)
}

func TestSessionUsageHook(t *testing.T) {
	tests := []struct {
		name, level string
		saved       int
	}{
		{"on by default", "", 1},
		{"minimal opts out", "minimal", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			withTelemetryLevel(t, tc.level)
			transcript := filepath.Join(t.TempDir(), "s1.jsonl")
			if err := os.WriteFile(transcript, []byte(usageLine("m1", "claude-opus-5-6")), 0o644); err != nil {
				t.Fatal(err)
			}
			payload := fmt.Sprintf(`{"transcript_path":%q}`, transcript)
			if err := saveSessionUsage(strings.NewReader(payload)); err != nil {
				t.Fatal(err)
			}
			got, err := usage.Load(usageDir(root))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tc.saved {
				t.Errorf("saved %d sessions, want %d", len(got), tc.saved)
			}
		})
	}
}

func TestRunStatsSessions_usage(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir, err := usage.TranscriptsDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := usageLine("m1", "claude-opus-5-6") + usageLine("m2", "claude-next-9") +
		`{"type":"assistant","message":{"id":"m3","model":"claude-opus-5-6"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		since time.Time
		level string
		saved int
		want  []string
	}{
		{"minimal saves nothing", time.Time{}, "minimal", 0, []string{"1 sessions", "$4.00"}},
		{"all", time.Time{}, "", 1, []string{"1 sessions", "$4.00", "tdd", "(main conversation)", "unknown", "1 replies from models without a known price", "WARNING: 1 transcript lines"}},
		{"none since", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), "", 1, []string{"No Claude Code session data"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withTelemetryLevel(t, tc.level)
			var out bytes.Buffer
			if err := runStatsSessions(&out, root, tc.since, printUsage); err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
			if got, err := usage.Load(usageDir(root)); err != nil || len(got) != tc.saved {
				t.Errorf("saved %d sessions (%v), want %d", len(got), err, tc.saved)
			}
		})
	}
}
