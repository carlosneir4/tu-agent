package docsite

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolveReturnsTheCitedLines(t *testing.T) {
	t.Parallel()
	const spaced = "order docs/pay rules.go"
	tests := []struct {
		name    string
		path    string
		tracked string
		// edited replaces the file after git has it.
		edited string
		cited  citation
		want   snippet
	}{
		{
			name:    "windows line endings and spaces in the path",
			path:    spaced,
			tracked: "package orders\r\n\r\nfunc Pay() string {\r\n\treturn \"paid\"\r\n}\r\n",
			cited:   citation{File: spaced, Find: "func Pay(", Lines: 2},
			want:    snippet{startLine: 3, lines: []string{"func Pay() string {", "\treturn \"paid\""}},
		},
		{
			name:    "last line without a line break",
			path:    "orders/pay.go",
			tracked: "package orders\n\nfunc Pay() {\n}",
			cited:   citation{File: "orders/pay.go", Find: "func Pay(", Lines: 2},
			want:    snippet{startLine: 3, lines: []string{"func Pay() {", "}"}},
		},
		{
			name:    "edits that are not committed",
			path:    "orders/pay.go",
			tracked: "package orders\n\nfunc Pay() {}\n",
			edited:  "package orders\n\n// Pay is new.\nfunc Pay() { println() }\n",
			cited:   citation{File: "orders/pay.go", Find: "func Pay(", Lines: 1},
			want:    snippet{startLine: 4, lines: []string{"func Pay() { println() }"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			write := func(content string) {
				t.Helper()
				full := filepath.Join(root, filepath.FromSlash(tt.path))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(tt.tracked)
			git("init", "-q")
			git("config", "core.autocrlf", "false")
			git("add", "-A")
			if tt.edited != "" {
				write(tt.edited)
			}

			files, err := openRepoFiles(t.Context(), root)
			if err != nil {
				t.Fatalf("openRepoFiles: %v", err)
			}
			// An open file would stop Windows from removing the folder.
			defer func() {
				if err := files.close(); err != nil {
					t.Errorf("close: %v", err)
				}
			}()
			got, err := files.resolve(tt.cited)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if got.startLine != tt.want.startLine {
				t.Errorf("startLine = %d, want %d", got.startLine, tt.want.startLine)
			}
			if !slices.Equal(got.lines, tt.want.lines) {
				t.Errorf("lines = %q, want %q", got.lines, tt.want.lines)
			}
		})
	}
}
