package extract

import (
	"testing"

	"github.com/carlosneir4/tu-agent/internal/graph"
)

// resolvePy parses a fictional Python repo (path -> source) and resolves it.
func resolvePy(t *testing.T, files map[string]string) []graph.Edge {
	t.Helper()
	var nodes []graph.Node
	var metas []graph.FileMeta
	var refs []graph.Ref
	for path, src := range files {
		f, err := ParsePython(path, []byte(src))
		if err != nil {
			t.Fatalf("ParsePython(%s): %v", path, err)
		}
		nodes = append(nodes, f.Nodes...)
		metas = append(metas, f.Meta)
		refs = append(refs, f.Refs...)
	}
	edges, _ := ResolveWithNodes(nodes, metas, refs, "")
	return edges
}

func findEdge(edges []graph.Edge, from, to string, kind graph.EdgeKind) (graph.Edge, bool) {
	for _, e := range edges {
		if e.From == from && e.To == to && e.Kind == kind {
			return e, true
		}
	}
	return graph.Edge{}, false
}

func TestResolvePython_imports(t *testing.T) {
	const invoice = "RATE = 2\n\nclass Invoice:\n    pass\n\ndef compute():\n    return RATE\n"
	src := func(extra map[string]string) map[string]string {
		files := map[string]string{
			"src/billing/__init__.py":       "",
			"src/billing/invoice.py":        invoice,
			"src/billing/tax/__init__.py":   "",
			"src/billing/tax/rules.py":      "def rule():\n    pass\n",
			"src/billing/tax/deep/local.py": "",
		}
		for p, s := range extra {
			files[p] = s
		}
		return files
	}
	tests := []struct {
		name, from, code, to string
	}{
		{"src layout class", "tests/test_x.py", "from billing.invoice import Invoice\n", "src/billing/invoice.py"},
		{"src layout function", "tests/test_x.py", "from billing.invoice import compute\n", "src/billing/invoice.py"},
		{"src layout constant", "tests/test_x.py", "from billing.invoice import RATE\n", "src/billing/invoice.py"},
		{"aliased", "tests/test_x.py", "from billing.invoice import compute as c\n", "src/billing/invoice.py"},
		{"module from package", "tests/test_x.py", "from billing import invoice\n", "src/billing/invoice.py"},
		{"plain import", "tests/test_x.py", "import billing.tax.rules\n", "src/billing/tax/rules.py"},
		{"package itself", "tests/test_x.py", "import billing\n", "src/billing/__init__.py"},
		{"wildcard", "tests/test_x.py", "from billing.invoice import *\n", "src/billing/invoice.py"},
		{"inside a function", "tests/test_x.py", "def f():\n    from billing.invoice import RATE\n", "src/billing/invoice.py"},
		{"relative symbol", "src/billing/app.py", "from .invoice import RATE\n", "src/billing/invoice.py"},
		{"relative module", "src/billing/app.py", "from . import invoice\n", "src/billing/invoice.py"},
		{"relative parent", "src/billing/tax/app.py", "from ..invoice import compute\n", "src/billing/invoice.py"},
		{"relative in __init__", "src/billing/tax/__init__.py", "from .rules import rule\n", "src/billing/tax/rules.py"},
		{"sibling script", "scripts/run.py", "import helper\n", "scripts/helper.py"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			edges := resolvePy(t, src(map[string]string{"scripts/helper.py": "", tc.from: tc.code}))
			e, ok := findEdge(edges, tc.from, tc.to, graph.EdgeImports)
			if !ok {
				t.Fatalf("no imports edge %s -> %s", tc.from, tc.to)
			}
			if e.Confidence != graph.ConfExact {
				t.Errorf("confidence = %q, want exact", e.Confidence)
			}
		})
	}
}

func TestResolvePython_importsThatMustNotLink(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
	}{
		{"stdlib name used by a script elsewhere", map[string]string{
			"scripts/json.py": "", "src/billing/__init__.py": "", "src/billing/app.py": "import json\n"}},
		{"stdlib name used by a module of the same package", map[string]string{
			"src/billing/__init__.py": "", "src/billing/json.py": "", "src/billing/app.py": "import json\n"}},
		{"relative import above the repo", map[string]string{
			"json.py": "", "app.py": "from ..json import loads\n"}},
		{"two roots with the same module name", map[string]string{
			"a/src/billing/__init__.py": "", "b/src/billing/__init__.py": "", "tests/test_x.py": "import billing\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, e := range resolvePy(t, tc.files) {
				if e.Kind == graph.EdgeImports {
					t.Errorf("unexpected imports edge %s -> %s", e.From, e.To)
				}
			}
		})
	}
}

func TestResolvePython_extendsThroughImport(t *testing.T) {
	files := map[string]string{
		"src/billing/__init__.py": "from .base import Base\n",
		"src/billing/base.py":     "class Base:\n    pass\n",
		"src/billing/rel.py":      "from .base import Base\n\nclass Rel(Base):\n    pass\n",
		"app/abs.py":              "from billing.base import Base\n\nclass Abs(Base):\n    pass\n",
		"app/reexport.py":         "from billing import Base\n\nclass Re(Base):\n    pass\n",
	}
	edges := resolvePy(t, files)
	for _, from := range []string{"src/billing/rel.py::Rel", "app/abs.py::Abs", "app/reexport.py::Re"} {
		if _, ok := findEdge(edges, from, "src/billing/base.py::Base", graph.EdgeExtends); !ok {
			t.Errorf("no extends edge from %s to Base", from)
		}
	}
}

func TestResolvePython_calls(t *testing.T) {
	files := map[string]string{
		"src/billing/__init__.py": "",
		"src/billing/queue.py":    "class Queue:\n    def pop(self):\n        pass\n\n    def settle(self):\n        pass\n\n    def drain(self):\n        self.pop()\n\ndef build():\n    pass\n",
		"src/other/build.py":      "def build():\n    pass\n",
		"src/billing/user.py":     "from .queue import Queue\n\ndef use(q):\n    q.pop()\n",
		"src/billing/lists.py":    "def f(items):\n    items.pop()\n",
		"src/billing/typed.py":    "def g(q):\n    q.settle()\n",
		"src/billing/fn.py":       "from .queue import build\n\ndef h():\n    build()\n",
	}
	edges := resolvePy(t, files)
	const pop = "src/billing/queue.py::Queue.pop"
	tests := []struct {
		name, from, to string
		want           bool
	}{
		{"builtin method name without an import", "src/billing/lists.py::f", pop, false},
		{"builtin method name backed by an import", "src/billing/user.py::use", pop, true},
		{"builtin method name in the same file", "src/billing/queue.py::Queue.drain", pop, true},
		{"distinctive method name without an import", "src/billing/typed.py::g", "src/billing/queue.py::Queue.settle", true},
		{"imported function", "src/billing/fn.py::h", "src/billing/queue.py::build", true},
		{"namesake of the imported function", "src/billing/fn.py::h", "src/other/build.py::build", false},
	}
	for _, tc := range tests {
		if _, ok := findEdge(edges, tc.from, tc.to, graph.EdgeCalls); ok != tc.want {
			t.Errorf("%s: calls edge present = %v, want %v", tc.name, ok, tc.want)
		}
	}
}
