package tdd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/carlosneir4/tu-agent/internal/config"
	"github.com/carlosneir4/tu-agent/internal/testresult"
)

func TestIsTestPath_Python(t *testing.T) {
	cases := map[string]bool{
		"tests/test_login.py":     true,
		"app/login_test.py":       true,
		"test_login.py":           true,
		"conftest.py":             true,
		"tests/__init__.py":       true,
		"tests/helpers/fakes.py":  true,
		`tests\test_login.py`:     true,
		"app/login.py":            false,
		"app/contest.py":          false,
		"app/latest.py":           false,
		"tests/fixtures/data.txt": false,
	}
	for p, want := range cases {
		if got := isTestPath(p); got != want {
			t.Errorf("isTestPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestPytestReportEnv(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PYTEST_ADDOPTS", "-q")
	got := pytestReportEnv(root)
	want := `PYTEST_ADDOPTS=-q "--rootdir=` + filepath.ToSlash(root) + `" "--junitxml=` + filepath.ToSlash(root) + `/.tu-agent/test-results/pytest.xml" --continue-on-collection-errors`
	if got != want {
		t.Errorf("pytestReportEnv = %q, want %q", got, want)
	}
}

func TestPyNewTestsRedReason(t *testing.T) {
	const f = "tests/test_login.py"
	root := t.TempDir()
	helper := filepath.Join(resolvedRoot(root), "tests", "helpers.py")
	collection := func(msg string) testresult.Case {
		return testresult.Case{Name: "tests.test_login", Status: testresult.Error, Message: msg}
	}
	inModule := func(s testresult.Status) testresult.Case {
		return testresult.Case{Class: "tests.test_login", Name: "test_a", Status: s}
	}
	tests := []struct {
		name         string
		files        []string
		cases        []testresult.Case
		wantReason   string
		wantFeedback string
	}{
		{"failing test is red", []string{f}, []testresult.Case{inModule(testresult.Fail)}, "", ""},
		{"failing method in a test class is red", []string{f},
			[]testresult.Case{{Class: "tests.test_login.TestLogin", Name: "test_a", Status: testresult.Fail}}, "", ""},
		{"nested file is matched by its full path", []string{"services/api/" + f},
			[]testresult.Case{{Class: "services.api.tests.test_login", Status: testresult.Fail}}, "", ""},
		{"same-named file elsewhere does not count", []string{"services/worker/" + f},
			[]testresult.Case{{Class: "services.api.tests.test_login", Status: testresult.Fail}}, "build_failed", "no result"},
		{"missing test helper module is not red", []string{f},
			[]testresult.Case{collection("E   ModuleNotFoundError: No module named 'tests.fakes'")}, "build_failed", "cannot be collected"},
		{"missing name in a test helper is not red", []string{f},
			[]testresult.Case{collection("E   ImportError: cannot import name 'fake' from 'tests.helpers' (unknown location)")}, "build_failed", "cannot be collected"},
		{"helper imported by its bare name is not red", []string{f},
			[]testresult.Case{collection("E   ImportError: cannot import name 'fake' from 'helpers' (" + helper + ")")}, "build_failed", "cannot be collected"},
		{"missing module under test is red", []string{f},
			[]testresult.Case{collection("Traceback:\nE   ModuleNotFoundError: No module named 'app.login'")}, "", ""},
		{"missing name under test is red", []string{f},
			[]testresult.Case{collection("E   ImportError: cannot import name 'login' from 'app'")}, "", ""},
		{"helper files need no proof", []string{f, "tests/__init__.py", "conftest.py"}, []testresult.Case{inModule(testresult.Fail)}, "", ""},
		{"syntax error is not red", []string{f}, []testresult.Case{collection("E   SyntaxError: invalid syntax")}, "build_failed", "cannot be collected"},
		{"passing test is not red", []string{f}, []testresult.Case{inModule(testresult.Pass)}, "not_red", "tests green without production: " + f},
		{"every green file is named", []string{f, "tests/test_b.py"},
			[]testresult.Case{inModule(testresult.Pass), {Class: "tests.test_b", Status: testresult.Pass}}, "not_red", f + ", tests/test_b.py"},
		{"skipped test is not red", []string{f}, []testresult.Case{inModule(testresult.Skipped)}, "build_failed", "skipped"},
		{"no result quotes the runner output", []string{f}, nil, "build_failed", "pytest: command not found"},
		{"another file's failure does not count", []string{f},
			[]testresult.Case{{Class: "tests.test_login_extra", Status: testresult.Fail}}, "build_failed", "no result"},
		{"only helpers proves nothing", []string{"conftest.py"}, nil, "not_red", "no new pytest module"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fb, reason := pyNewTestsRedReason(root, testresult.Report{Cases: tt.cases}, tt.files, "sh: pytest: command not found")
			if reason != tt.wantReason || (fb == "") != (tt.wantFeedback == "") || !strings.Contains(fb, tt.wantFeedback) {
				t.Errorf("got (%q, %q), want reason %q and feedback containing %q", fb, reason, tt.wantReason, tt.wantFeedback)
			}
		})
	}
}

// A red Python test must not vouch for a Java test that is green on arrival.
func TestGateRedPythonDoesNotBypassJUnitProof(t *testing.T) {
	root := t.TempDir()
	writeFileT(t, root, "tests/test_a.py", "")
	writeFileT(t, root, "src/test/java/com/acme/FooTest.java", "")
	writeFileT(t, root, "canned.xml",
		`<testsuites><testsuite><testcase classname="tests.test_a" name="test_a"><failure>assert 1 == 2</failure></testcase></testsuite></testsuites>`)
	writeFileT(t, root, "target/surefire-reports/TEST-com.acme.FooTest.xml",
		`<testsuite><testcase classname="com.acme.FooTest" name="testFoo"/></testsuite>`)
	cfg := config.Config{Tdd: config.TddConfig{
		TestCommand: "mkdir -p .tu-agent/test-results && cp canned.xml .tu-agent/test-results/pytest.xml; false"}}

	res, err := RunGate(context.Background(), cfg, root, "", "a", "", "red",
		"tests/test_a.py,src/test/java/com/acme/FooTest.java", "", ResolveTestRunner)
	if err != nil {
		t.Fatalf("RunGate: %v", err)
	}
	if res.OK || !strings.Contains(res.Feedback, "FooTest.java") {
		t.Errorf("want the green JUnit file rejected, got %+v", res)
	}
}

// A run that never reaches pytest must not be judged by the previous report.
func TestGateRedIgnoresPreviousPytestReport(t *testing.T) {
	root := t.TempDir()
	writeFileT(t, root, "tests/test_a.py", "")
	writeFileT(t, root, ".tu-agent/test-results/pytest.xml",
		`<testsuites><testsuite><testcase classname="tests.test_a" name="test_a"><failure>assert 1 == 2</failure></testcase></testsuite></testsuites>`)
	cfg := config.Config{Tdd: config.TddConfig{TestCommand: "false"}}

	res, err := RunGate(context.Background(), cfg, root, "", "a", "", "red", "tests/test_a.py", "", ResolveTestRunner)
	if err != nil {
		t.Fatalf("RunGate: %v", err)
	}
	if res.OK || !strings.Contains(res.Feedback, "no result") {
		t.Errorf("want the stale report ignored, got %+v", res)
	}
}

// pytestOrSkip returns a Python that has pytest, skipping the test without one.
// Set PYTEST_PYTHON to pick a Python.
func pytestOrSkip(t *testing.T) string {
	t.Helper()
	py := os.Getenv("PYTEST_PYTHON")
	if py == "" {
		py = "python3"
	}
	if err := exec.Command(py, "-m", "pytest", "--version").Run(); err != nil {
		t.Skipf("pytest not available through %s: %v", py, err)
	}
	return filepath.ToSlash(py)
}

// Two services with equally named tests, and pytest run in only one of them.
func TestGatePytestServiceDirectory(t *testing.T) {
	py := pytestOrSkip(t)
	root := t.TempDir()
	const body = "def test_a():\n    assert 1 == 2\n"
	writeFileT(t, root, "services/api/tests/test_a.py", body)
	writeFileT(t, root, "services/worker/tests/test_a.py", body)
	cfg := config.Config{Tdd: config.TddConfig{TestCommand: `cd services/api && "` + py + `" -m pytest`}}

	for file, want := range map[string]bool{
		"services/api/tests/test_a.py":    true,
		"services/worker/tests/test_a.py": false,
	} {
		res, err := RunGate(context.Background(), cfg, root, "", "a", "", "red", file, "", ResolveTestRunner)
		if err != nil {
			t.Fatalf("RunGate(%s): %v", file, err)
		}
		if res.OK != want {
			t.Errorf("%s: OK = %v, want %v (%+v)", file, res.OK, want, res)
		}
	}
}

// TestGatePytestEndToEnd drives RED and GREEN against a real pytest. It is
// skipped where pytest is not installed.
func TestGatePytestEndToEnd(t *testing.T) {
	py := pytestOrSkip(t)
	// A space in the path checks the quoting of the report option.
	root := filepath.Join(t.TempDir(), "my repo")
	writeFileT(t, root, "app/__init__.py", "")
	writeFileT(t, root, "tests/test_cart.py",
		"from app.cart import total\n\n\nclass TestTotal:\n    def test_sum(self):\n        assert total([1, 2]) == 3\n")
	writeFileT(t, root, ".tu-agent/tdd/features/cart.feature", "@s1\nScenario: sum\n")
	cfg := config.Config{Tdd: config.TddConfig{TestCommand: `"` + py + `" -m pytest`}}
	gate := func(expect string) GateResult {
		t.Helper()
		res, err := RunGate(context.Background(), cfg, root, "", "cart", "@s1", expect, "tests/test_cart.py", ".tu-agent/tdd", ResolveTestRunner)
		if err != nil {
			t.Fatalf("RunGate(%s): %v", expect, err)
		}
		return res
	}

	if res := gate("red"); !res.OK {
		t.Fatalf("missing module must be red, got %+v", res)
	}
	writeFileT(t, root, "app/cart.py", "def total(items):\n    return 0\n")
	if res := gate("red"); !res.OK {
		t.Fatalf("failing assertion must be red, got %+v", res)
	}
	if res := gate("green"); res.OK {
		t.Fatalf("green gate must fail while the test fails, got %+v", res)
	}
	writeFileT(t, root, "app/cart.py", "def total(items):\n    return sum(items)  # done\n")
	if res := gate("green"); !res.OK {
		t.Fatalf("green gate must pass once implemented, got %+v", res)
	}
	if res := gate("red"); res.OK || res.Reason != "not_red" {
		t.Fatalf("passing test must not be red, got %+v", res)
	}
	writeFileT(t, root, "tests/test_cart.py", "def test_sum():\n    assert True\n")
	if res := gate("green"); res.OK || !strings.Contains(res.Feedback, "mutated") {
		t.Fatalf("changed test must be rejected, got %+v", res)
	}
}
