package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/graph"
	"github.com/carlosneir4/tu-agent/internal/graph/extract"
	"github.com/carlosneir4/tu-agent/internal/graph/store"
	"github.com/carlosneir4/tu-agent/internal/memory"
)

func TestRelinkObservations_DerivesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// Seed a graph with one class node named OrderService.
	if err := os.MkdirAll(filepath.Join(dir, ".tu-agent", "graph"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	gs, err := store.Open(filepath.Join(dir, ".tu-agent", "graph", "graph.db"), extract.ExtractorVersion)
	if err != nil {
		t.Fatalf("graph open: %v", err)
	}
	if err := gs.ReplaceFileNodes("src/OrderService.java",
		[]graph.Node{{ID: "src/OrderService.java::OrderService", Kind: graph.KindClass, Name: "OrderService", Path: "src/OrderService.java"}},
		nil, nil); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	_ = gs.Close()

	// Seed a note that names OrderService in prose + a manual link to another node.
	ms, err := memory.Open(memoryDBPath(dir))
	if err != nil {
		t.Fatalf("mem open: %v", err)
	}
	o, err := ms.Upsert("bug-pattern/x", "OrderService loses state on retry", memory.UpsertOpts{Type: "bug-pattern"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Relate(o.ID, "src/Other.java::Other", "documents"); err != nil {
		t.Fatal(err)
	}
	_ = ms.Close()

	// Relink twice — must be idempotent (no duplicate auto links).
	var buf strings.Builder
	if err := relinkObservations(&buf, true); err != nil {
		t.Fatalf("relink 1: %v", err)
	}
	if err := relinkObservations(&buf, true); err != nil {
		t.Fatalf("relink 2: %v", err)
	}

	ms, _ = memory.Open(memoryDBPath(dir))
	defer ms.Close()
	rels, err := ms.RelationsFrom([]string{o.ID})
	if err != nil {
		t.Fatal(err)
	}
	var auto, manual int
	for _, r := range rels {
		switch r.Type {
		case "documents_auto":
			auto++
			if r.ToID != "src/OrderService.java::OrderService" {
				t.Errorf("auto link to wrong node: %s", r.ToID)
			}
		case "documents":
			manual++
		}
	}
	if auto != 1 {
		t.Errorf("auto links = %d, want 1 (idempotent)", auto)
	}
	if manual != 1 {
		t.Errorf("manual link clobbered: %d, want 1", manual)
	}
}

func TestBuildNameIndex_UniqueClassFileOnly(t *testing.T) {
	nodes := []graph.Node{
		{ID: "a/OrderService.java::OrderService", Kind: graph.KindClass, Name: "OrderService"},
		{ID: "a/OrderService.java", Kind: graph.KindFile, Name: "OrderService.java"},
		{ID: "x/Dup.java::Dup", Kind: graph.KindClass, Name: "Dup"},
		{ID: "y/Dup.java::Dup", Kind: graph.KindClass, Name: "Dup"},            // collision -> omitted
		{ID: "f/foo.java::compute", Kind: graph.KindFunction, Name: "compute"}, // function -> ignored
	}
	idx := buildNameIndex(nodes)
	if idx["OrderService"] != "a/OrderService.java::OrderService" {
		t.Errorf("OrderService not indexed: %v", idx)
	}
	if _, ok := idx["Dup"]; ok {
		t.Errorf("colliding name Dup must be omitted")
	}
	if _, ok := idx["compute"]; ok {
		t.Errorf("function names must be ignored")
	}
}

func TestBuildFuncIndex(t *testing.T) {
	idx := buildFuncIndex([]graph.Node{
		{ID: "a.py::compute_total", Kind: graph.KindFunction, Name: "compute_total"},
		{ID: "q.py::Queue.pop", Kind: graph.KindFunction, Name: "Queue.pop"},
		{ID: "s.py::Stack.pop", Kind: graph.KindFunction, Name: "Stack.pop"},
		{ID: "q.py::Queue.drain", Kind: graph.KindFunction, Name: "Queue.drain"},
		{ID: "x.go::Run", Kind: graph.KindFunction, Name: "Run"},
		{ID: "y.go::Run", Kind: graph.KindFunction, Name: "Run"},
		{ID: "t.py::test_total", Kind: graph.KindTest, Name: "test_total"},
	})
	tests := []struct{ name, want string }{
		{"compute_total", "a.py::compute_total"},
		{"Queue.pop", "q.py::Queue.pop"},
		{"drain", "q.py::Queue.drain"},
		{"pop", ""},        // two classes have it
		{"Run", ""},        // two files have it
		{"test_total", ""}, // tests are not note subjects
	}
	for _, tc := range tests {
		if got := idx[tc.name]; got != tc.want {
			t.Errorf("idx[%q] = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestGraphContext_ShowsNotesAboutTheTarget drives the whole path a note takes:
// saved in prose, linked by relink, shown by the query the protocol requires
// before an edit.
func TestGraphContext_ShowsNotesAboutTheTarget(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	files := map[string]string{
		"billing.py": "def compute_total(items):\n    return sum(items)\n\n\ndef other():\n    pass\n",
		"app.py":     "from billing import compute_total\n\n\ndef checkout(items):\n    return compute_total(items)\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := captureStdout(t, func() error { return runGraphBuild("") }); err != nil {
		t.Fatalf("build: %v", err)
	}
	ms, err := memory.Open(memoryDBPath("."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ms.Upsert("gotcha/rounding", "compute_total must not round per line", memory.UpsertOpts{Type: "gotcha"}); err != nil {
		t.Fatal(err)
	}
	if err := ms.Close(); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	if err := relinkObservations(&buf, true); err != nil {
		t.Fatalf("relink: %v", err)
	}

	tests := []struct {
		target string
		want   bool
	}{
		{"compute_total", true},
		{"billing.py", true}, // the file that holds it
		{"other", false},     // same file, different function
		{"app.py", false},    // only a caller
	}
	for _, tc := range tests {
		t.Run(tc.target, func(t *testing.T) {
			out, err := runGraphContext(tc.target, 2, 50)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(out, "gotcha/rounding"); got != tc.want {
				t.Errorf("note shown = %v, want %v:\n%s", got, tc.want, out)
			}
		})
	}
}
