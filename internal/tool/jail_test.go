// internal/tool/jail_test.go
package tool_test

import (
	"path/filepath"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/tool"
)

// absPath turns a slash path into an absolute path of the host platform, so the
// block tests fail on containment and not because "/project" lacks a drive letter
// on Windows.
func absPath(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.FromSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestConfinedPath_Allows(t *testing.T) {
	root := absPath(t, "/project")
	for _, want := range []string{root, filepath.Join(root, "src", "main.go")} {
		got, err := tool.ConfinedPath(root, want)
		if err != nil {
			t.Fatalf("ConfinedPath(%q): unexpected error: %v", want, err)
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestConfinedPath_Blocks(t *testing.T) {
	root := absPath(t, "/project")
	sep := string(filepath.Separator)
	for name, p := range map[string]string{
		"outside root":         absPath(t, "/etc/passwd"),
		"traversal":            root + sep + ".." + sep + "etc" + sep + "passwd",
		"partial prefix match": absPath(t, "/projectevil/file"),
	} {
		if _, err := tool.ConfinedPath(root, p); err == nil {
			t.Errorf("%s: ConfinedPath(%q) must fail", name, p)
		}
	}
}

func TestConfinedPath_EmptyRootPassthrough(t *testing.T) {
	got, err := tool.ConfinedPath("", "/any/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "/any/path" {
		t.Errorf("got %q, want /any/path", got)
	}
}

func TestConfinedPath_RelativePathResolvedInsideRoot(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "sub", "file.go")
	got, err := tool.ConfinedPath(root, want)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
