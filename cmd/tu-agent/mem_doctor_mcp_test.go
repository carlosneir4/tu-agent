package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

// @s7
// memory doctor must also be reachable as an MCP tool (the capability-parity
// rule: CLI + MCP tool for every deterministic feature). Named mem_doctor for
// consistency with the mem_* tool family (mem_save, mem_search, mem_recent,
// mem_relate, mem_rescope, mem_delete, mem_reconcile, mem_export, mem_import,
// mem_clusters, mem_conflicts, mem_session_*). servedToolNames (mcp_test.go)
// enumerates tools actually served by newMCPServer via a real client
// connection, so this compiles today and fails at runtime naming the tool
// that is missing, exactly like TestGetBridgesToolRegistered.
func TestMCP_DoctorToolRegistered(t *testing.T) {
	t.Chdir(t.TempDir())
	if !servedToolNames(t)["mem_doctor"] {
		t.Fatal("newMCPServer does not serve mem_doctor")
	}
}

// @s7
// The MCP tool must derive the SAME candidate classes as the CLI, from the
// same store state — here, a live note (decision/cache-v1) superseded by a
// foreign author's newer note (decision/cache-v2), the class-2
// superseded-but-live case. CLI and MCP output are asserted by substring, not
// byte-equality: the MCP SDK's typed tool result wraps queryOutput as JSON
// text, so the note's topic keys and phrasing are the portable contract, not
// the surrounding envelope (see TestMCP_getFlowParityWithCLI's own note on
// this wrapping).
func TestMCP_DoctorReturnsSameCandidateClassesAsCLI(t *testing.T) {
	t.Chdir(t.TempDir())

	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v1", "v1 body", memory.UpsertOpts{Author: "bruno", Type: "decision"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("decision/cache-v2", "v2 body", memory.UpsertOpts{
		Author: "ana", Type: "decision", Supersedes: []string{"decision/cache-v1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}

	// CLI side.
	cliCmd := findMemorySubcommand(t, "doctor")
	var cliBuf bytes.Buffer
	cliCmd.SetOut(&cliBuf)
	if err := cliCmd.RunE(cliCmd, nil); err != nil {
		t.Fatalf("memory doctor (CLI): %v", err)
	}
	cliOut := cliBuf.String()

	// MCP side.
	ctx := t.Context()
	clientT, serverT := mcp.NewInMemoryTransports()
	srv := newMCPServer()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil)
	session, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	mcpOut := callTool(t, session, "mem_doctor", map[string]any{})

	for _, want := range []string{"decision/cache-v1", "decision/cache-v2"} {
		if !strings.Contains(cliOut, want) {
			t.Fatalf("precondition: CLI doctor output missing %q:\n%s", want, cliOut)
		}
		if !strings.Contains(mcpOut, want) {
			t.Errorf("mem_doctor (MCP) missing %q that the CLI reports;\nCLI:\n%s\nMCP:\n%s", want, cliOut, mcpOut)
		}
	}
}
