package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/carlosneir4/tu-agent/internal/usage"
)

func TestPrintBehavior(t *testing.T) {
	at := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	busy := usage.Key{Model: "claude-opus-5-6", Skill: "tdd"}
	quiet := usage.Key{Model: "claude-haiku-5-5"}
	s := usage.Session{ID: "s1", Start: at, End: at,
		Rows: []usage.Row{
			{Key: busy, Totals: usage.Totals{Replies: 9, ToolCalls: 200}},
			{Key: quiet, Totals: usage.Totals{Replies: 1, ToolCalls: 3}},
		},
		Events: []usage.Event{
			{Key: busy, Signal: usage.MissingFile, Time: at, Tool: "Read"},
			{Key: busy, Signal: usage.Blocked, Time: at, Tool: "Bash"},
		},
	}
	tests := []struct {
		name    string
		session usage.Session
		want    []string
		absent  string
	}{
		{"signals", s, []string{"2 in 203 tool calls", "not proof", "1.0", "too few calls", "tdd", "session s1"}, ""},
		{"none", usage.Session{ID: "s2", Start: at, End: at, Rows: s.Rows}, []string{"0 in 203 tool calls"}, "Latest"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printBehavior(&out, []usage.Session{tc.session})
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
			if tc.absent != "" && strings.Contains(out.String(), tc.absent) {
				t.Errorf("output should not contain %q:\n%s", tc.absent, out.String())
			}
		})
	}
}
