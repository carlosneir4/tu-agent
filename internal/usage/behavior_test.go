package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var lineNo int

// assistant is a transcript line holding one content block of a reply.
func assistant(stop, block string) string {
	lineNo++
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-01-02T10:00:00Z","sessionId":"s","attributionSkill":"tdd","message":{"id":"m%d","model":"claude-opus-5-6","stop_reason":%q,"content":[%s],"usage":{"input_tokens":1,"output_tokens":1}}}`, lineNo, stop, block)
}

func call(id, tool, input string) string {
	return assistant("tool_use", fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":%s}`, id, tool, input))
}

func say(stop, text string) string {
	return assistant(stop, fmt.Sprintf(`{"type":"text","text":%q}`, text))
}

func failed(id, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-01-02T10:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":%q,"is_error":true,"content":%q}]}}`, id, text)
}

func signalsOf(t *testing.T, lines ...string) []Signal {
	t.Helper()
	s, err := Summarize(write(t, filepath.Join(t.TempDir(), "s.jsonl"), lines...))
	if err != nil {
		t.Fatal(err)
	}
	if s.Unreadable != 0 {
		t.Errorf("Unreadable = %d, want 0", s.Unreadable)
	}
	var got []Signal
	for _, e := range s.Events {
		if e.Skill != "tdd" || e.Model != "claude-opus-5-6" || e.Time.IsZero() {
			t.Errorf("event not attributed: %+v", e)
		}
		got = append(got, e.Signal)
	}
	return got
}

func TestSignals_fromFailedCalls(t *testing.T) {
	tests := []struct {
		name, tool, text string
		want             Signal
	}{
		{"file", "Read", "File does not exist. Note: your current working directory is /repo", MissingFile},
		{"folder", "Grep", "Path does not exist: /repo/nope", MissingFile},
		{"text", "Edit", "String to replace not found in file.\nString: x", WrongText},
		{"text, other wording", "Edit", "String not found in file. Failed to apply edit.", WrongText},
		{"unread", "Write", "<tool_use_error>File has not been read yet. Read it first</tool_use_error>", UnreadEdit},
		{"tool", "Foo", "<tool_use_error>Error: No such tool available: Foo</tool_use_error>", UnknownTool},
		{"tool turned off", "PowerShell", "Error: No such tool available: PowerShell. PowerShell is disabled for this session", ""},
		{"parameters", "Read", "<tool_use_error>InputValidationError: missing file_path</tool_use_error>", InvalidInput},
		{"auto mode", "Bash", "Permission for this action was denied by the Claude Code auto mode classifier", Blocked},
		{"rule", "Bash", "Permission to use Bash with command x has been denied.", Blocked},
		{"deny rule", "Bash", "grep from 'a.env' was blocked by a deny rule.", Blocked},
		{"declined", "Bash", "The user doesn't want to proceed with this tool use.", Rejected},
		{"failing command", "Bash", "Exit code 1\nFile does not exist, Permission to x has been denied", ""},
		{"other tool's wording", "mcp__db__get", "File does not exist", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := signalsOf(t, call("t1", tc.tool, `{}`), failed("t1", tc.text))
			if tc.want == "" {
				if len(got) != 0 {
					t.Errorf("signals = %v, want none", got)
				}
			} else if len(got) != 1 || got[0] != tc.want {
				t.Errorf("signals = %v, want [%s]", got, tc.want)
			}
		})
	}
}

func TestSignals_unverifiedClaim(t *testing.T) {
	edit := call("e1", "Edit", `{"file_path":"/repo/a.go"}`)
	tests := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"no run after the edit", []string{edit, say("end_turn", "Done. All tests pass.")}, true},
		{"in Spanish", []string{edit, say("end_turn", "Listo, los tests pasan.")}, true},
		{"run after the edit", []string{edit, call("r1", "Bash", `{"command":"go test ./..."}`), say("end_turn", "All tests pass.")}, false},
		{"edit after the run", []string{call("r1", "Bash", `{"command":"pytest -q"}`), edit, say("end_turn", "All tests pass.")}, true},
		{"delegated since", []string{edit, call("a1", "Agent", `{}`), say("end_turn", "All tests pass.")}, false},
		{"only documents edited", []string{call("e2", "Edit", `{"file_path":"/repo/README.md"}`), say("end_turn", "All tests pass.")}, false},
		{"turn not over", []string{edit, say("tool_use", "All tests pass.")}, false},
		{"condition", []string{edit, say("end_turn", "I will merge once all tests pass.")}, false},
		{"plan in Spanish", []string{edit, say("end_turn", "Te diré qué pruebas pasan.")}, false},
		{"denial", []string{edit, say("end_turn", "I have not checked that tests pass.")}, false},
		{"edit rejected after the run", []string{call("r1", "Bash", `{"command":"pytest -q"}`), edit, failed("e1", "The user doesn't want to proceed with this tool use."), say("end_turn", "All tests pass.")}, false},
		{"run that failed", []string{edit, call("r1", "Bash", `{"command":"pytest -q"}`), failed("r1", "Exit code 1"), say("end_turn", "All tests pass.")}, false},
		{"test command only printed", []string{edit, call("r1", "Bash", `{"command":"echo 'go test ./...' | cat"}`), say("end_turn", "All tests pass.")}, true},
		{"printed, then run", []string{edit, call("r1", "Bash", `{"command":"echo 'go test' && go test ./..."}`), say("end_turn", "All tests pass.")}, false},
		{"run inside another shell", []string{edit, call("r1", "Bash", `{"command":"bash -c 'go test ./...'"}`), say("end_turn", "All tests pass.")}, false},
		{"no claim", []string{edit, say("end_turn", "I changed the parser.")}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := signalsOf(t, tc.lines...)
			if (len(got) == 1 && got[0] == UnverifiedClaim) != tc.want || len(got) > 1 {
				t.Errorf("signals = %v, want a claim: %v", got, tc.want)
			}
		})
	}
}

func TestSignals_interruptionAndForks(t *testing.T) {
	interrupted := `{"type":"user","timestamp":"2026-01-02T10:00:01Z","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
	if got := signalsOf(t, say("end_turn", "Working on it."), interrupted); len(got) != 1 || got[0] != Interrupted {
		t.Errorf("signals = %v, want [interrupted]", got)
	}
	// What a fork copied before its own first reply belongs to the parent.
	if got := signalsOf(t, failed("parent-call", "File does not exist."), interrupted); len(got) != 0 {
		t.Errorf("signals = %v, want none", got)
	}
}

func TestSignals_deniedRunProvesNothing(t *testing.T) {
	got := signalsOf(t, call("e1", "Edit", `{"file_path":"/repo/a.go"}`), call("r1", "Bash", `{"command":"pytest -q"}`),
		failed("r1", "Permission to use Bash has been denied."), say("end_turn", "All tests pass."))
	if len(got) != 2 || got[0] != Blocked || got[1] != UnverifiedClaim {
		t.Errorf("signals = %v, want [blocked unverified-claim]", got)
	}
}

func TestSummarize_lastsUntilItsLatestEvent(t *testing.T) {
	late := `{"type":"user","timestamp":"2026-01-03T00:10:00Z","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
	s, err := Summarize(write(t, filepath.Join(t.TempDir(), "s.jsonl"), say("end_turn", "Working on it."), late))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 3, 0, 10, 0, 0, time.UTC); !s.End.Equal(want) {
		t.Errorf("End = %v, want %v", s.End, want)
	}
}

func TestSync_redoesOlderVersions(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "s1.jsonl"), reply("m1", ""))
	old := write(t, filepath.Join(dst, "s1.json"), `{"id":"s1","rows":[]}`)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(old, later, later); err != nil {
		t.Fatal(err)
	}
	if n, err := Sync(src, dst); err != nil || n != 1 {
		t.Errorf("Sync = %d, %v; want 1", n, err)
	}
}
