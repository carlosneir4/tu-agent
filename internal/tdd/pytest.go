package tdd

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/carlosneir4/tu-agent/internal/testresult"
)

// pytestReportEnv returns the PYTEST_ADDOPTS entry that makes pytest write the
// JUnit report the gate reads. An environment variable reaches pytest through
// any wrapper in tdd.test_command (uv run, poetry run, make), and every other
// test runner ignores it. Options the user already exports are kept.
//
// --continue-on-collection-errors matters because pytest otherwise stops at the
// first file it cannot import, which is the normal state of a new test.
func pytestReportEnv(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	// pytest splits the variable like a shell does: forward slashes survive that
	// on Windows, and the quotes keep a path with spaces in one piece.
	report := filepath.ToSlash(filepath.Join(root, testresult.PytestReportRel))
	opts := `"--junitxml=` + report + `" --continue-on-collection-errors`
	if prev := strings.TrimSpace(os.Getenv("PYTEST_ADDOPTS")); prev != "" {
		opts = prev + " " + opts
	}
	return "PYTEST_ADDOPTS=" + opts
}

// isPytestModule reports whether pytest collects p by default (test_*.py or
// *_test.py), so the file must hold tests of its own.
func isPytestModule(p string) bool {
	base := path.Base(strings.ReplaceAll(p, "\\", "/"))
	return strings.HasSuffix(base, "_test.py") ||
		(strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"))
}

// isPythonTestPath reports whether the slash path p is Python test code: a
// pytest module, a conftest.py, or a helper inside a test or tests directory.
func isPythonTestPath(p string) bool {
	if !strings.HasSuffix(p, ".py") {
		return false
	}
	if isPytestModule(p) || path.Base(p) == "conftest.py" {
		return true
	}
	for _, dir := range strings.Split(path.Dir(p), "/") {
		if dir == "test" || dir == "tests" {
			return true
		}
	}
	return false
}

// pytestCasesForFile returns the report cases that belong to a Python file.
// pytest names a case's class after the dotted module, plus the test class when
// there is one ("tests.test_login.TestLogin"). A file that could not be imported
// gets a single error case with no class and the module as its name.
func pytestCasesForFile(rep testresult.Report, file string) []testresult.Case {
	stem := strings.TrimSuffix(strings.ReplaceAll(file, "\\", "/"), ".py")
	base := path.Base(stem)
	var out []testresult.Case
	for _, c := range rep.Cases {
		module := c.Class
		if module == "" {
			module = c.Name
		}
		// Cut the module after the file's own name to drop any test class.
		parts := strings.Split(module, ".")
		for i, part := range parts {
			if part != base {
				continue
			}
			modPath := strings.Join(parts[:i+1], "/")
			if stem == modPath || strings.HasSuffix(stem, "/"+modPath) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// maxOutputLines caps the pytest output quoted in gate feedback.
const maxOutputLines = 20

// pyNewTestsRedReason proves each new pytest module red from the suite's report.
// A failing test is red. So is a file that cannot import the code under test:
// that code does not exist yet, which is the normal first red in Python. Any
// other collection error (a syntax error, say) is a broken test, not a red one.
//
// Helper files (conftest.py, tests/__init__.py) hold no tests and need no proof
// of their own, but at least one new file must be a real test module. A
// non-empty feedback is a violation; output is the runner's, quoted when pytest
// produced no result to judge.
func pyNewTestsRedReason(rep testresult.Report, files []string, output string) (feedback, reason string) {
	modules := 0
	var green []string
	for _, f := range files {
		if !isPytestModule(f) {
			continue
		}
		modules++
		cases := pytestCasesForFile(rep, f)
		if len(cases) == 0 {
			return fmt.Sprintf("pytest reported no result for new test file %s — check that it declares tests and that "+
				"tdd.test_command runs pytest over it. Runner output:\n%s", f, tail(output, maxOutputLines)), "build_failed"
		}
		red, ran := false, false
		for _, c := range cases {
			if c.Class == "" && c.Status == testresult.Error && !isImportError(c.Message) {
				return fmt.Sprintf("new test file %s cannot be collected — fix the test file itself:\n%s",
					f, tail(c.Message, maxOutputLines)), "build_failed"
			}
			if c.Status != testresult.Skipped {
				ran = true
			}
			if c.Status == testresult.Fail || c.Status == testresult.Error {
				red = true
			}
		}
		if !ran {
			return fmt.Sprintf("new test file %s is skipped entirely — tests must run and fail, not be skipped", f), "build_failed"
		}
		if !red {
			green = append(green, f)
		}
	}
	if len(green) > 0 {
		return "tests green without production: " + strings.Join(green, ", "), "not_red"
	}
	if modules == 0 {
		return "no new pytest module (test_*.py or *_test.py) — write the failing tests first", "not_red"
	}
	return "", ""
}

// isImportError reports whether a collection error ends in a failed import.
// pytest prefixes the final exception line with "E".
func isImportError(msg string) bool {
	for _, line := range strings.Split(msg, "\n") {
		l := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "E "))
		if strings.HasPrefix(l, "ModuleNotFoundError:") || strings.HasPrefix(l, "ImportError:") {
			return true
		}
	}
	return false
}
