package main

import (
	"bytes"
	"strings"
	"testing"
)

// The gap this command closes: search/list print only firstLine(content, 80), so
// a reader (human or agent) had no CLI path to the full body and would resort to
// opening the SQLite file by hand.
func TestMemoryShowPrintsFullBody(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	body := "first line of the note\n" +
		"second line that a search preview would never reach because the preview stops at eighty characters\n" +
		"third line"
	runMemorySave(t, "decision/long-note", body)

	var buf bytes.Buffer
	memoryShowCmd.SetOut(&buf)
	if err := memoryShowCmd.RunE(memoryShowCmd, []string{"decision/long-note"}); err != nil {
		t.Fatalf("memory show: %v", err)
	}
	out := buf.String()

	for _, want := range []string{"first line of the note", "second line that a search preview", "third line"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q, got:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "decision/long-note") {
		t.Errorf("output missing the topic key header, got:\n%s", out)
	}
}

// An unknown key must fail loudly rather than print nothing — a silent empty
// result is what sent the agent digging into the database file.
func TestMemoryShowUnknownKeyErrors(t *testing.T) {
	resetMemoryCmds(t)
	t.Cleanup(func() { resetMemoryCmds(t) })
	t.Chdir(t.TempDir())

	runMemorySave(t, "decision/exists", "body")

	var buf bytes.Buffer
	memoryShowCmd.SetOut(&buf)
	err := memoryShowCmd.RunE(memoryShowCmd, []string{"decision/nope"})
	if err == nil {
		t.Fatal("expected an error for an unknown topic key")
	}
	if !strings.Contains(err.Error(), "decision/nope") {
		t.Errorf("error should name the missing key, got: %v", err)
	}
}

func TestMemoryShowRequiresExactlyOneArg(t *testing.T) {
	if err := memoryShowCmd.Args(memoryShowCmd, []string{}); err == nil {
		t.Error("no args must be rejected")
	}
	if err := memoryShowCmd.Args(memoryShowCmd, []string{"a", "b"}); err == nil {
		t.Error("two args must be rejected")
	}
	if err := memoryShowCmd.Args(memoryShowCmd, []string{"a"}); err != nil {
		t.Errorf("one arg must be accepted, got: %v", err)
	}
}

// memory show must be reachable as a subcommand, not just an exported var.
func TestMemoryShowIsRegistered(t *testing.T) {
	for _, c := range memoryCmd.Commands() {
		if c.Name() == "show" {
			return
		}
	}
	t.Fatal("memory show is not registered on the memory command")
}
