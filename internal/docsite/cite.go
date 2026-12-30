package docsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/carlosneir4/tu-agent/internal/codegen"
)

const (
	maxFileMB   = 4
	maxFileSize = maxFileMB << 20
)

// snippet is the code that a citation points to.
type snippet struct {
	startLine int
	lines     []string
}

// repoFiles reads the files of the repo that can be published.
type repoFiles struct {
	root *os.Root
	// modes has the git mode of each tracked file.
	modes map[string]string
	cache map[string]fileText
}

// fileText is the result of reading a file once: its lines, or why it cannot
// be used.
type fileText struct {
	lines []string
	err   error
}

func openRepoFiles(ctx context.Context, root string) (*repoFiles, error) {
	modes, err := trackedModes(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("docsite.openRepoFiles: %w", err)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("docsite.openRepoFiles: %w", err)
	}
	return &repoFiles{root: dir, modes: modes, cache: map[string]fileText{}}, nil
}

func (r *repoFiles) close() error {
	if err := r.root.Close(); err != nil {
		return fmt.Errorf("docsite.repoFiles.close: %w", err)
	}
	return nil
}

// resolve finds the cited code. Its error is a mistake in the citation.
func (r *repoFiles) resolve(c citation) (snippet, error) {
	lines, err := r.lines(c.File)
	if err != nil {
		return snippet{}, err
	}
	count, start := 0, 0
	for i, line := range lines {
		if strings.Contains(line, c.Find) {
			count++
			start = i
		}
	}
	if count != 1 {
		return snippet{}, fmt.Errorf("the text %q is on %d lines of %q; it must be on exactly one", c.Find, count, c.File)
	}
	if available := len(lines) - start; c.Lines > available {
		return snippet{}, fmt.Errorf("the citation is longer than %q; lines available from the text to the end: %d",
			c.File, available)
	}
	return snippet{startLine: start + 1, lines: lines[start : start+c.Lines]}, nil
}

// lines returns the lines of a file without their line endings. Its error is a
// mistake in the source, and names the file.
func (r *repoFiles) lines(name string) ([]string, error) {
	text, ok := r.cache[name]
	if !ok {
		text.lines, text.err = r.readLines(name)
		r.cache[name] = text
	}
	return text.lines, text.err
}

func (r *repoFiles) readLines(name string) ([]string, error) {
	mode, tracked := r.modes[name]
	if !tracked {
		return nil, fmt.Errorf("%q is not a file that git tracks in this repo", name)
	}
	if mode != "100644" && mode != "100755" {
		return nil, fmt.Errorf("%q is a link or a submodule in git, not a regular file", name)
	}
	if err := r.requireRegular(name); err != nil {
		return nil, err
	}
	data, err := r.readLimited(name)
	if err != nil {
		return nil, unreadable(name, err)
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("%q is larger than %d MB", name, maxFileMB)
	}
	text := string(data)
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, fmt.Errorf("%q is not a text file in UTF-8", name)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n"), nil
}

// requireRegular also rejects a link in a parent folder: a tracked path could
// then lead to a file that git ignores.
func (r *repoFiles) requireRegular(name string) error {
	for i, char := range name {
		if char != '/' {
			continue
		}
		info, err := r.root.Lstat(name[:i])
		if err != nil {
			return unreadable(name, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is inside %q, which is a link or not a folder on disk", name, name[:i])
		}
	}
	info, err := r.root.Lstat(name)
	if err != nil {
		return unreadable(name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file on disk", name)
	}
	return nil
}

// readLimited reads at most one byte more than the limit, which is enough to
// know that the file is too large.
func (r *repoFiles) readLimited(name string) ([]byte, error) {
	file, err := r.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxFileSize+1))
}

func unreadable(name string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%q does not exist on disk", name)
	}
	// The path error repeats the name.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("%q cannot be read: %w", name, err)
}

func (c *checker) checkCitation(at place, cited citation) {
	noFind := blank(cited.Find)
	manyLines := strings.ContainsAny(cited.Find, "\r\n")
	c.addInvalid(at, []fieldRule{
		{"file", blank(cited.File), "is missing"},
		{"find", noFind, "is missing"},
		{"find", !noFind && manyLines, "must be one line of text"},
		{"lines", cited.Lines < 1, "must be 1 or more"},
	})
	if blank(cited.File) {
		return
	}
	if noFind || manyLines {
		if _, err := c.files.lines(cited.File); err != nil {
			c.add(at.location, "%s: %v", at.path, err)
		}
		return
	}
	// A wrong number of lines must not hide a mistake in the file or the text.
	cited.Lines = max(cited.Lines, 1)
	code, err := c.files.resolve(cited)
	if err != nil {
		c.add(at.location, "%s: %v", at.path, err)
		return
	}
	if codegen.ContentLikelySecret(strings.Join(code.lines, "\n")) {
		c.add(at.location, "%s: the cited lines of %q look like they have a secret; cite other lines", at.path, cited.File)
	}
}

func (c *checker) checkTest(at place, test testRef) {
	c.addInvalid(at, []fieldRule{
		{"file", blank(test.File), "is missing"},
		{"name", blank(test.Name), "is missing"},
	})
	if blank(test.File) {
		return
	}
	lines, err := c.files.lines(test.File)
	if err != nil {
		c.add(at.location, "%s: %v", at.path, err)
		return
	}
	if !blank(test.Name) && !definesTest(test.File, lines, test.Name) {
		c.add(at.location, "%s: the test %q was not found in %q", at.path, test.Name, test.File)
	}
}

// fieldRule is a rule that one field of an object breaks when broken is true.
type fieldRule struct {
	field   string
	broken  bool
	message string
}

// addInvalid adds one problem for all the broken rules of an object, so an
// empty object is one mistake.
func (c *checker) addInvalid(at place, rules []fieldRule) {
	var broken []string
	for _, r := range rules {
		if r.broken && !c.bad.has(at.field(r.field)) {
			broken = append(broken, r.field+" "+r.message)
		}
	}
	if len(broken) > 0 {
		c.add(at.location, "%s is not valid: %s", at.path, joinWords(broken))
	}
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

// definesTest looks for the definition in Go and Python. Other languages have
// many ways to name a test, so there it looks for the name as a whole word.
func definesTest(file string, lines []string, name string) bool {
	found := func(line string) bool { return hasWord(line, name) }
	switch path.Ext(file) {
	case ".go":
		found = func(line string) bool { return strings.Contains(line, "func "+name+"(") }
	case ".py":
		found = func(line string) bool { return strings.Contains(line, "def "+name+"(") }
	}
	for _, line := range lines {
		if found(line) {
			return true
		}
	}
	return false
}

// hasWord says if word is in the text and is not part of a longer name.
func hasWord(text, word string) bool {
	for start := 0; ; {
		i := strings.Index(text[start:], word)
		if i < 0 {
			return false
		}
		i += start
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(word):])
		if !inName(before) && !inName(after) {
			return true
		}
		start = i + len(word)
	}
}

func inName(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
