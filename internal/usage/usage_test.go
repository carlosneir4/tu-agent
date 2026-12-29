package usage

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path string, lines ...string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// reply is one transcript line; extra adds top-level fields.
func reply(id, extra string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-01-02T10:00:00Z","sessionId":"s1"%s,"message":{"id":%q,"model":"claude-opus-5-6","usage":{"input_tokens":10,"output_tokens":100,"cache_read_input_tokens":1000,"cache_creation_input_tokens":30,"cache_creation":{"ephemeral_5m_input_tokens":10,"ephemeral_1h_input_tokens":20},"speed":"standard"}}}`, extra, id)
}

func TestSummarize_groupsAndCountsEachReplyOnce(t *testing.T) {
	dir := t.TempDir()
	path := write(t, filepath.Join(dir, "s1.jsonl"),
		`{"type":"user","message":{"content":"the word \"assistant\" in a prompt"}}`,
		`{"type":"summary","message":"assistant","subtype":"assistant"}`,
		reply("m1", ""), reply("m1", ""), // one line per content block
		reply("m2", `,"attributionSkill":"tdd"`),
		reply("copied", `,"requestSessionId":"parent"`), // fork: belongs to its parent
		reply("m3", `,"requestSessionId":"s1"`),
		`{"type":"assistant","message":{"id":"x","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}`,
		`{"type":"assistant","message":{"id":"half`,
	)
	write(t, filepath.Join(dir, "s1", "subagents", "agent-a.jsonl"), reply("a1", `,"attributionAgent":"qa"`))
	write(t, filepath.Join(dir, "s1", "subagents", "nested", "agent-b.jsonl"), reply("b1", ""))

	s, err := Summarize(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "s1" || s.Unreadable != 0 {
		t.Errorf("ID = %q, Unreadable = %d; want s1, 0", s.ID, s.Unreadable)
	}
	want := map[Key]int{
		{Model: "claude-opus-5-6"}:                           2,
		{Model: "claude-opus-5-6", Skill: "tdd"}:             1,
		{Model: "claude-opus-5-6", Agent: "qa"}:              1,
		{Model: "claude-opus-5-6", Agent: "(unnamed agent)"}: 1,
	}
	if len(s.Rows) != len(want) {
		t.Errorf("rows = %+v, want %d groups", s.Rows, len(want))
	}
	for _, r := range s.Rows {
		if r.Replies != want[r.Key] {
			t.Errorf("%+v: replies = %d, want %d", r.Key, r.Replies, want[r.Key])
		}
		n := int64(r.Replies)
		if got := (Tokens{10 * n, 100 * n, 1000 * n, 10 * n, 20 * n}); r.Tokens != got {
			t.Errorf("%+v: tokens = %+v, want %+v", r.Key, r.Tokens, got)
		}
	}
}

// A format change must be visible, never a silent zero.
func TestSummarize_reportsUnreadableReplies(t *testing.T) {
	tests := []struct{ name, line string }{
		{"usage missing", `{"type":"assistant","message":{"id":"m","model":"claude-opus-5-6"}}`},
		{"token field renamed", `{"type":"assistant","message":{"id":"m","model":"claude-opus-5-6","usage":{"in":1,"output_tokens":2}}}`},
		{"token field retyped", `{"type":"assistant","message":{"id":"m","model":"claude-opus-5-6","usage":{"input_tokens":"1","output_tokens":2}}}`},
		{"id missing", `{"type":"assistant","message":{"model":"claude-opus-5-6","usage":{"input_tokens":1,"output_tokens":2}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Summarize(write(t, filepath.Join(t.TempDir(), "s.jsonl"), tc.line))
			if err != nil {
				t.Fatal(err)
			}
			if s.Unreadable != 1 || len(s.Rows) != 0 {
				t.Errorf("Unreadable = %d, rows = %v; want 1 and none", s.Unreadable, s.Rows)
			}
		})
	}
}

func TestCost(t *testing.T) {
	const m = 1_000_000
	each := Tokens{Input: m, Output: m, CacheRead: m, CacheWrite5m: m, CacheWrite1h: m}
	tests := []struct {
		name, model, speed, geo string
		tokens                  Tokens
		want                    float64
		ok                      bool
	}{
		{"every kind of token", "claude-opus-5-6", "standard", "", each, 4 + 20 + 0.20 + 5 + 8, true},
		{"dated ID", "claude-haiku-4-5-20251001", "", "", Tokens{Input: m}, 1, true},
		{"tagged ID", "claude-opus-5-6[1m]", "", "", Tokens{Input: m}, 4, true},
		{"fast mode", "claude-opus-5-6", "fast", "", Tokens{Output: m}, 40, true},
		{"US inference", "claude-opus-5-6", "", "us", Tokens{Output: m}, 22, true},
		{"short Haiku prompt", "claude-haiku-5-5", "", "", Tokens{Input: 1000, Output: m}, 0.5001, true},
		{"long Haiku prompt, mostly cached", "claude-haiku-5-5", "", "", Tokens{CacheRead: 200_000, Output: m}, 2.51, true},
		{"unknown model", "claude-next-9", "", "", each, 0, false},
		{"fast mode not sold", "claude-sonnet-5-6", "fast", "", each, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := cost(tc.model, tc.speed, tc.geo, tc.tokens)
			if ok != tc.ok || math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("cost = %v, %v; want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestSync_readsOnlyWhatChanged(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "usage")
	path := write(t, filepath.Join(src, "s1.jsonl"), reply("m1", ""))
	sync := func(want int) {
		t.Helper()
		n, err := Sync(src, dst)
		if err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("Sync read %d sessions, want %d", n, want)
		}
	}
	sync(1)
	sync(0)

	write(t, path, reply("m1", ""), reply("m2", "")) // the session was resumed
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	sync(1)

	// Totals outlive the transcript, which Claude Code deletes after a while.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	sync(0)
	got, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Rows[0].Replies != 2 {
		t.Errorf("Load = %+v, want one session with 2 replies", got)
	}
}

func TestSync_noticesSubagentsThatFinishLater(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "s1.jsonl"), reply("m1", ""))
	if _, err := Sync(src, dst); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(src, "s1", "subagents")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	path := write(t, filepath.Join(sub, "agent-1.jsonl"), reply("m2", ""))
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if n, err := Sync(src, dst); err != nil || n != 1 {
		t.Errorf("Sync = %d, %v; want 1", n, err)
	}
}

func TestLoad_missingDir(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "none"))
	if err != nil || len(got) != 0 {
		t.Errorf("Load = %v, %v; want none", got, err)
	}
}
