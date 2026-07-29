package main

import (
	"context"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

func TestHandleMemShow_ReturnsFullBody(t *testing.T) {
	t.Chdir(t.TempDir())
	ms, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		t.Fatal(err)
	}
	body := "opening line\nmiddle line well beyond the eighty-character preview that search prints\nclosing line"
	if _, err := ms.Upsert("decision/mcp-note", body, memory.UpsertOpts{Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	_, out, err := handleMemShow(context.Background(), nil, memShowMCPInput{Topic: "decision/mcp-note"})
	if err != nil {
		t.Fatalf("handleMemShow: %v", err)
	}
	for _, want := range []string{"opening line", "middle line well beyond", "closing line", "decision/mcp-note"} {
		if !strings.Contains(out.Result, want) {
			t.Errorf("result missing %q:\n%s", want, out.Result)
		}
	}
}

func TestHandleMemShow_UnknownTopicErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	_, _, err := handleMemShow(context.Background(), nil, memShowMCPInput{Topic: "decision/absent"})
	if err == nil {
		t.Fatal("expected an error for an unknown topic key")
	}
	if !strings.Contains(err.Error(), "decision/absent") {
		t.Errorf("error should name the missing key, got: %v", err)
	}
}

func TestHandleMemShow_EmptyTopicErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, _, err := handleMemShow(context.Background(), nil, memShowMCPInput{}); err == nil {
		t.Fatal("expected an error when topic is empty")
	}
}

func TestMemShowInMCPToolNames(t *testing.T) {
	t.Chdir(t.TempDir())
	if !servedToolNames(t)["mem_show"] {
		t.Error("newMCPServer does not serve mem_show")
	}
}
