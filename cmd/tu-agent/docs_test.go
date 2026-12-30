package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const docsIndexJSON = `{
  "title": "Orders", "description": "Takes and ships orders.", "language": "en",
  "actors": [{"id": "customer", "label": "Customer", "icon": "hand", "highlight": true}],
  "areas": [{"title": "Sales", "colour": "green", "processes": [
    {"id": "checkout", "title": "Checkout", "description": "From cart to delivery", "icon": "workflow"}]}]
}
`

const docsCheckoutJSON = `{
  "root": {
    "title": "Checkout", "intro": "How an order is paid.", "colour": "green", "icon": "workflow",
    "steps": [
      {"id": "pay", "row": 0, "column": 0, "kind": "action", "actor": "customer",
       "icon": "credit-card", "title": "Pay", "summary": "The customer pays.", "inner": "refund",
       "citations": [{"file": "orders/orders.go", "find": "func Pay(", "lines": 3}]},
      {"id": "ship", "row": 1, "column": 0, "kind": "action", "actor": "customer",
       "icon": "package", "title": "Ship", "summary": "The order is shipped.",
       "citations": [{"file": "orders/orders.go", "find": "func Ship(", "lines": 3}]},
      {"id": "done", "row": 2, "column": 0, "kind": "end",
       "icon": "flag", "title": "Done", "summary": "Nothing more to do."}
    ],
    "arrows": [
      {"from": "pay", "to": "ship", "route": "down"},
      {"from": "pay", "to": "done", "route": "left", "lane": 2, "label": "nothing to ship"},
      {"from": "ship", "to": "done", "route": "down"}
    ]
  },
  "inner": {"refund": {
    "title": "Refund", "intro": "How a payment is returned.", "colour": "amber", "icon": "undo-2",
    "steps": [
      {"id": "ask", "row": 0, "column": 0, "kind": "action", "actor": "customer",
       "icon": "hand", "title": "Ask for a refund", "summary": "The customer asks.",
       "citations": [{"file": "orders/orders.go", "find": "func Refund(", "lines": 3}]},
      {"id": "refused", "row": 1, "column": 0, "kind": "stop",
       "icon": "circle-x", "title": "Refused", "summary": "The order was not paid.",
       "citations": [{"file": "orders/orders.go", "find": "return \"refused\"", "lines": 1}]}
    ],
    "arrows": [{"from": "ask", "to": "refused", "route": "down"}]
  }}
}
`

const docsOrdersGo = `package orders

func Pay() string {
	return "paid"
}

func Ship() string {
	return "shipped"
}

func Refund() string {
	return "refused"
}
`

func writeDocsRepoFiles(t *testing.T, checkout string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	writeFileTree(t, dir, "orders/orders.go", docsOrdersGo)
	writeFileTree(t, dir, "docs/wiki/source/index.json", docsIndexJSON)
	writeFileTree(t, dir, "docs/wiki/source/checkout.json", checkout)
	return dir
}

func commitDocsRepo(t *testing.T, dir string) {
	t.Helper()
	runGitIn(t, dir, "init", "-q")
	runGitIn(t, dir, "config", "user.name", "Ada Example")
	runGitIn(t, dir, "config", "user.email", "ada@example.com")
	runGitIn(t, dir, "config", "core.autocrlf", "false")
	runGitIn(t, dir, "add", "-A")
	runGitIn(t, dir, "commit", "-q", "-m", "feat: take and ship orders")
}

// docsCheckoutWithTwoMistakes has no actor in "pay" and no citation in "ship".
func docsCheckoutWithTwoMistakes(t *testing.T) string {
	t.Helper()
	content := docsCheckoutJSON
	for _, r := range [][2]string{
		{`"kind": "action", "actor": "customer",
       "icon": "credit-card"`, `"kind": "action",
       "icon": "credit-card"`},
		{`"summary": "The order is shipped.",
       "citations": [{"file": "orders/orders.go", "find": "func Ship(", "lines": 3}]}`, `"summary": "The order is shipped."}`},
	} {
		if strings.Count(content, r[0]) != 1 {
			t.Fatalf("the fixture must contain this text once: %s", r[0])
		}
		content = strings.Replace(content, r[0], r[1], 1)
	}
	return content
}

func runDocsCheck(t *testing.T) (string, error) {
	t.Helper()
	buf := &bytes.Buffer{}
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	rootCmd.SetArgs([]string{"docs", "check"})
	err := rootCmd.Execute()
	return buf.String(), err
}

func linesWith(text, part string) []string {
	var found []string
	for line := range strings.Lines(text) {
		if strings.Contains(line, part) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

// snapshotRepo maps each file and folder to its content hash and change time.
// It skips .git, where git itself may refresh its index.
func snapshotRepo(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			files[path] = "folder"
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files[path] = fmt.Sprintf("%x %s", sha256.Sum256(content), info.ModTime())
		return nil
	})
	if err != nil {
		t.Fatalf("reading the repo: %v", err)
	}
	return files
}

func TestDocsCommandIsInGraphGroup(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Name() == "docs" {
			if c.GroupID != "graph" {
				t.Errorf("docs GroupID = %q, want %q", c.GroupID, "graph")
			}
			return
		}
	}
	t.Error("rootCmd has no command named docs")
}

func TestDocsCheckAcceptsCorrectSourceAndWritesNothing(t *testing.T) {
	dir := writeDocsRepoFiles(t, docsCheckoutJSON)
	commitDocsRepo(t, dir)
	t.Chdir(dir)
	before := snapshotRepo(t, dir)

	out, err := runDocsCheck(t)
	if err != nil {
		t.Errorf("docs check failed on a correct source: %v\n%s", err, out)
	}
	if after := snapshotRepo(t, dir); !maps.Equal(before, after) {
		t.Errorf("docs check changed the repo\nbefore: %v\nafter:  %v", before, after)
	}
}

func TestDocsCheckListsAllMistakesInOneRun(t *testing.T) {
	dir := writeDocsRepoFiles(t, docsCheckoutWithTwoMistakes(t))
	commitDocsRepo(t, dir)
	t.Chdir(dir)

	out, err := runDocsCheck(t)
	if err == nil {
		t.Fatalf("docs check succeeded on a source with mistakes:\n%s", out)
	}
	// main prints the returned error too, so it is part of what the user reads.
	printed := out + "\n" + err.Error()
	for _, location := range []string{"checkout/checkout/pay", "checkout/checkout/ship"} {
		if got := linesWith(printed, location); len(got) != 1 {
			t.Errorf("got %d lines for %s, want 1:\n%s", len(got), location, printed)
		}
	}
}

func TestDocsCheckFailsInPlaceThatCannotBeChecked(t *testing.T) {
	// The test names must not contain the expected texts: t.TempDir puts them
	// in the path, and an error that prints the path would match by accident.
	t.Run("no source", func(t *testing.T) {
		dir := writeDocsRepoFiles(t, docsCheckoutJSON)
		commitDocsRepo(t, dir)
		if err := os.RemoveAll(filepath.Join(dir, "docs")); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		out, err := runDocsCheck(t)
		if err == nil || !strings.Contains(err.Error(), "docs/wiki/source") {
			t.Errorf("error = %v, want one that contains docs/wiki/source\n%s", err, out)
		}
	})
	t.Run("no repository", func(t *testing.T) {
		t.Chdir(writeDocsRepoFiles(t, docsCheckoutJSON))
		out, err := runDocsCheck(t)
		if err == nil || !strings.Contains(err.Error(), "git") {
			t.Errorf("error = %v, want one that contains git\n%s", err, out)
		}
	})
}

func TestDocsCheckMCPToolGivesSameAnswerAsCommand(t *testing.T) {
	dir := writeDocsRepoFiles(t, docsCheckoutWithTwoMistakes(t))
	commitDocsRepo(t, dir)
	t.Chdir(dir)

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

	var answer queryOutput
	raw := callTool(t, session, "docs_check", map[string]any{})
	if err := json.Unmarshal([]byte(raw), &answer); err != nil {
		t.Fatalf("docs_check did not return a result: %v\n%s", err, raw)
	}
	fromTool := linesWith(answer.Result, "checkout/checkout/")
	if len(fromTool) != 2 {
		t.Fatalf("docs_check lists %d problems, want 2:\n%s", len(fromTool), answer.Result)
	}

	out, _ := runDocsCheck(t)
	if fromCommand := linesWith(out, "checkout/checkout/"); !slices.Equal(fromTool, fromCommand) {
		t.Errorf("the tool and the command differ\ntool:    %q\ncommand: %q", fromTool, fromCommand)
	}
}
