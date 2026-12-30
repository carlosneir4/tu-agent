package docsite_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/carlosneir4/tu-agent/internal/docsite"
)

const (
	payStep  = "checkout/checkout/pay"
	shipStep = "checkout/checkout/ship"
)

// privateText is in every file that must not be published.
const privateText = "only-for-the-team"

const privateCode = `package orders

func Pay() string { return "` + privateText + `" }

func TestPayTwice(t *testing.T) { t.Log("` + privateText + `") }
`

func testRef(file, name string) []object {
	return []object{{"file": file, "name": name, "title": "Refuses a second payment"}}
}

func checkReport(t *testing.T, f *fixture) *docsite.CheckReport {
	t.Helper()
	report, err := docsite.Check(t.Context(), f.Root)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return report
}

// useFile cites the file in the step "pay" and names a test of it in "ship".
func useFile(f *fixture, path string) {
	f.Step("checkout", "pay")["citations"] = cite(path, "func Pay(", 1)
	f.Step("checkout", "ship")["tests"] = testRef(path, "TestPayTwice")
	f.Save()
}

// assertFileRejected expects one problem for each use made by useFile.
func assertFileRejected(t *testing.T, f *fixture, named string) {
	t.Helper()
	report := checkReport(t, f)
	assertProblems(t, report.Problems, map[string]string{payStep: named, shipStep: named})
	if out := report.Format(); strings.Contains(out, privateText) {
		t.Errorf("the output has the content of the file:\n%s", out)
	}
}

var listPosition = regexp.MustCompile(`\[\d+\]`)

// namesNumber ignores the numbers of positions such as "citations[0]".
func namesNumber(message string, n int) bool {
	message = listPosition.ReplaceAllString(message, "")
	return regexp.MustCompile(fmt.Sprintf(`\b%d\b`, n)).MatchString(message)
}

func assertNamesFileAndNumber(t *testing.T, p docsite.Problem, file string, n int) {
	t.Helper()
	if p.Location != payStep {
		t.Errorf("location = %q, want %q", p.Location, payStep)
	}
	if !strings.Contains(p.Message, file) || !namesNumber(p.Message, n) {
		t.Errorf("message %q does not name %s and the number %d", p.Message, file, n)
	}
}

func TestCheckRejectsFileThatMustNotBePublished(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		path  string
		setUp func(f *fixture)
		// named is the part of the path that the message must have, when it is
		// not the whole path.
		named string
	}{
		{name: "missing", path: "orders/missing.go"},
		{name: "outside the repo", path: "../other/pay.go", setUp: func(f *fixture) {
			f.Write("../other/pay.go", privateCode)
		}},
		{name: "outside the repo from a folder", path: "orders/../../other/pay.go", setUp: func(f *fixture) {
			f.Write("../other/pay.go", privateCode)
		}},
		{name: "ignored", path: ".env", setUp: func(f *fixture) {
			f.Track(".gitignore", ".env\n")
			f.Write(".env", privateCode)
		}},
		{name: "not tracked", path: "orders/new.go", setUp: func(f *fixture) {
			f.Write("orders/new.go", privateCode)
		}},
		{name: "link in git and normal file on disk", path: "orders/link.go", setUp: func(f *fixture) {
			f.Write("orders/link.go", privateCode)
			stageLink(f, "orders/link.go")
		}},
		{name: "folder", path: "orders"},
		{name: "deleted from disk", path: "orders/old.go", setUp: func(f *fixture) {
			f.Track("orders/old.go", privateCode)
			if err := os.Remove(filepath.Join(f.Root, "orders", "old.go")); err != nil {
				f.t.Fatal(err)
			}
		}},
		{name: "absolute from the root of the disk", path: "/orders/pay.go"},
		{name: "absolute with a drive", path: "C:/orders/pay.go"},
		{name: "backslash", path: `orders\open.go`, named: "open.go", setUp: func(f *fixture) {
			f.Track("orders/open.go", privateCode)
		}},
		{name: "git settings", path: ".git/private", setUp: func(f *fixture) {
			f.Write(".git/private", privateCode)
		}},
		{name: "other upper and lower case", path: "orders/Open.go", setUp: func(f *fixture) {
			f.Track("orders/open.go", privateCode)
		}},
		{name: "submodule", path: "vendor/lib", setUp: addSubmodule},
		{name: "file of a submodule", path: "vendor/lib/pay.go", setUp: addSubmodule},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if tt.setUp != nil {
				tt.setUp(f)
			}
			useFile(f, tt.path)
			if tt.named == "" {
				tt.named = tt.path
			}
			assertFileRejected(t, f, tt.named)
		})
	}
	t.Run("absolute path of a tracked file", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.Track("orders/open.go", privateCode)
		useFile(f, filepath.ToSlash(f.Root)+"/orders/open.go")
		assertFileRejected(t, f, "orders/open.go")
	})
}

// stageLink makes git see path as a link to ".env".
func stageLink(f *fixture, path string) {
	f.Write("target.txt", "../.env")
	f.StageAs("120000", f.Git("hash-object", "-w", "target.txt"), path)
}

func addSubmodule(f *fixture) {
	f.Write("vendor/lib/pay.go", privateCode)
	f.StageAs("160000", f.Git("rev-parse", "HEAD"), "vendor/lib")
}

func TestCheckRejectsLinkOnDisk(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		inGit func(f *fixture)
	}{
		{"git has a link", func(f *fixture) { stageLink(f, "orders/link.go") }},
		{"git has a normal file", func(f *fixture) { f.Track("orders/link.go", "package orders\n") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.inGit(f)
			f.Track(".gitignore", ".env\n")
			f.Write(".env", privateCode)
			link := filepath.Join(f.Root, "orders", "link.go")
			if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join("..", ".env"), link); err != nil {
				t.Skipf("the system does not allow links: %v", err)
			}
			useFile(f, "orders/link.go")
			assertFileRejected(t, f, "orders/link.go")
		})
	}
}

func TestCheckRejectsTextThatIsNotOnOneLine(t *testing.T) {
	t.Parallel()
	const file = "orders/pay.go"
	tests := []struct {
		name      string
		committed string
		// onDisk replaces the file after the commit.
		onDisk string
		count  int
	}{
		{name: "no line", committed: "package orders\n", count: 0},
		{name: "two lines", committed: "package orders\n\nfunc Pay() {}\n\n// func Pay() is above.\n", count: 2},
		{
			name:      "no line after an edit that is not committed",
			committed: "package orders\n\nfunc Pay() {}\n",
			onDisk:    "package orders\n",
			count:     0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Track(file, tt.committed)
			f.Git("commit", "-q", "-m", "refactor: change the payment")
			if tt.onDisk != "" {
				f.Write(file, tt.onDisk)
			}
			f.Step("checkout", "pay")["citations"] = cite(file, "func Pay(", 1)
			f.Save()
			assertNamesFileAndNumber(t, onlyProblem(t, f), file, tt.count)
		})
	}
}

func TestCheckComparesLengthOfCitationWithFile(t *testing.T) {
	t.Parallel()
	const file = "orders/pay.go"
	// The text is on line 8 of 10.
	content := "package orders\n" + strings.Repeat("\n", 6) + "func Pay() string {\n\treturn \"paid\"\n}"
	for _, end := range []struct{ name, text string }{
		{"with a final line break", "\n"},
		{"without a final line break", ""},
	} {
		for _, tt := range []struct {
			lines int
			ok    bool
		}{{3, true}, {4, false}, {5, false}, {math.MaxInt, false}} {
			t.Run(fmt.Sprintf("%s, %d lines", end.name, tt.lines), func(t *testing.T) {
				t.Parallel()
				f := newFixture(t)
				f.Track(file, content+end.text)
				f.Step("checkout", "pay")["citations"] = cite(file, "func Pay(", tt.lines)
				f.Save()
				if tt.ok {
					assertProblems(t, check(t, f), nil)
					return
				}
				assertNamesFileAndNumber(t, onlyProblem(t, f), file, 3)
			})
		}
	}
}

func TestCheckAcceptsUnusualButCorrectCitation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, path, content string
		lines               int
	}{
		{
			name: "windows line endings and spaces in the path", path: "order docs/pay rules.go",
			content: "package orders\r\n\r\nfunc Pay() {\r\n}\r\n", lines: 2,
		},
		{
			name: "text twice on the same line", path: "orders/twice.go",
			content: "package orders\n\nfunc Pay() {} // func Pay() is short.\n", lines: 1,
		},
		{
			name: "ignored file that git tracks", path: "generated/pay.go",
			content: "package orders\n\nfunc Pay() {}\n", lines: 1,
		},
		{
			name: "letters outside ASCII in the path", path: "orders/café.go",
			content: "package orders\n\nfunc Pay() {} // café\n", lines: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Track(".gitignore", "generated/\n")
			f.Track(tt.path, tt.content)
			f.Step("checkout", "pay")["citations"] = cite(tt.path, "func Pay(", tt.lines)
			f.Save()
			assertProblems(t, check(t, f), nil)
		})
	}
}

func TestCheckReportsIncompleteCitationOnce(t *testing.T) {
	t.Parallel()
	const file = "orders/pay.go"
	const find = "func (s *Service) Pay("
	tests := []struct {
		name, field string
		value       []object
		named       string
	}{
		{"empty citation", "citations", []object{{}}, "citations"},
		{"zero lines", "citations", cite(file, find, 0), "lines"},
		{"negative lines", "citations", cite(file, find, -1), "lines"},
		{"no lines", "citations", []object{{"file": file, "find": find}}, "lines"},
		{"lines is a text", "citations", []object{{"file": file, "find": find, "lines": "7"}}, "lines"},
		{"empty find", "citations", cite(file, "", 7), "find"},
		{"find is a number", "citations", []object{{"file": file, "find": 7, "lines": 7}}, "find"},
		{"find with a line break", "citations", cite(file, "error {\n\tif", 7), "find"},
		{"file is a number", "citations", []object{{"file": 7, "find": find, "lines": 7}}, "file"},
		{"empty test", "tests", []object{{}}, "tests"},
		{"test without a name", "tests", testRef("orders/pay_test.go", ""), "name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Step("checkout", "pay")[tt.field] = tt.value
			f.Save()
			assertProblems(t, check(t, f), map[string]string{payStep: tt.named})
		})
	}
}

func TestCheckRejectsFileThatIsNotText(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, path, content string }{
		{"binary", "orders/image.bin", "func Pay(\x00\x01\x02)\n"},
		{"not UTF-8", "orders/latin.go", "package orders\n\nfunc Pay() {} // caf\xe9\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Track(tt.path, tt.content)
			f.Step("checkout", "pay")["citations"] = cite(tt.path, "func Pay(", 1)
			f.Save()
			report := checkReport(t, f)
			assertProblems(t, report.Problems, map[string]string{payStep: tt.path})
			if out := report.Format(); !utf8.ValidString(out) || strings.ContainsRune(out, 0) {
				t.Errorf("the output has broken text: %q", out)
			}
		})
	}
}

func TestCheckReportsEachMistakeInSharedFileAtItsStep(t *testing.T) {
	t.Parallel()
	const file = "orders/pay.go"
	const find = "func (s *Service) Pay("
	for _, tt := range []struct {
		name      string
		pay, ship []object
		want      map[string]string
	}{
		{"both correct", cite(file, find, 7), cite(file, "errors.New(", 1), nil},
		{"different mistakes", cite(file, "func Gone(", 1), cite(file, find, 99),
			map[string]string{payStep: file, shipStep: file}},
		{"same mistake", cite(file, "func Gone(", 1), cite(file, "func Gone(", 1),
			map[string]string{payStep: file, shipStep: file}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Step("checkout", "pay")["citations"] = tt.pay
			f.Step("checkout", "ship")["citations"] = tt.ship
			f.Save()
			assertProblems(t, check(t, f), tt.want)
		})
	}
}

func TestCheckLooksForAuthoredTests(t *testing.T) {
	t.Parallel()
	const (
		goFile     = "orders/pay_test.go"
		pythonFile = "orders/test_pay.py"
		webFile    = "web/pay.test.ts"
	)
	tests := []struct {
		name, file, test, content string
		found                     bool
	}{
		{"go", goFile, "TestPayTwice", "package orders\n\nfunc TestPayTwice(t *testing.T) {}\n", true},
		{"go, longer name", goFile, "TestPayTwice", "package orders\n\nfunc TestPayTwiceFails(t *testing.T) {}\n", false},
		{"go, only a comment and a call", goFile, "TestPayTwice",
			"package orders\n\n// TestPayTwice( was here.\nfunc TestAll(t *testing.T) { TestPayTwice(t) }\n", false},
		{"python", pythonFile, "test_pay_twice", "def test_pay_twice():\n    pass\n", true},
		{"python, inside a class", pythonFile, "test_pay_twice",
			"class TestPay:\n    def test_pay_twice(self):\n        pass\n", true},
		{"python, longer name", pythonFile, "test_pay_twice", "def test_pay_twice_fails():\n    pass\n", false},
		{"python, only a comment", pythonFile, "test_pay_twice", "# test_pay_twice( was here\n", false},
		{"other language", webFile, "payTwice", "test('payTwice', () => {})\n", true},
		{"other language, longer name", webFile, "payTwice", "test('payTwiceFails', () => {})\n", false},
		{"other language, end of a longer name", webFile, "payTwice", "test('cannot_payTwice', () => {})\n", false},
		{"other language, after a longer name", webFile, "payTwice",
			"test('payTwiceFails', () => {})\ntest('payTwice', () => {})\n", true},
		{"other language, name with signs", webFile, "pays (twice)", "test('pays (twice)', () => {})\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.Track(tt.file, tt.content)
			f.Step("checkout", "pay")["tests"] = testRef(tt.file, tt.test)
			f.Save()
			if tt.found {
				assertProblems(t, check(t, f), nil)
				return
			}
			got := onlyProblem(t, f)
			if got.Location != payStep || !containsAll(got.Message, []string{tt.test, tt.file}) {
				t.Errorf("problem %+v is not at %s or does not name %s and %s", got, payStep, tt.test, tt.file)
			}
		})
	}
}

// fakeAccessKey is made from parts, so that no scanner takes this file for a leak.
func fakeAccessKey() string { return strings.Join([]string{"AK", "IA", "QWERTYUIOP", "234567"}, "") }

func fakeWebToken() string {
	return strings.Join([]string{"gh", "p", "_", strings.Repeat("a1B2", 8)}, "")
}

func trackCodeWith(f *fixture, key string) {
	f.Track("orders/keys.go", "package orders\n\nfunc key() string {\n\treturn \""+key+"\"\n}\n\nfunc Safe() {}\n")
}

func saysSecret(p docsite.Problem) bool {
	return strings.Contains(strings.ToLower(p.Message), "secret")
}

func assertKeyIsHidden(t *testing.T, report *docsite.CheckReport, key string) {
	t.Helper()
	if strings.Contains(report.Format(), key) {
		t.Errorf("the output has the key:\n%s", report.Format())
	}
	for _, p := range report.Problems {
		if strings.Contains(p.Location+"\n"+p.Message, key) {
			t.Errorf("a problem has the key: %+v", p)
		}
	}
}

func TestCheckRejectsProbableSecret(t *testing.T) {
	t.Parallel()
	setInPay := func(field string) func(f *fixture, key string) {
		return func(f *fixture, key string) { f.Step("checkout", "pay")[field] = "Uses " + key }
	}
	tests := []struct {
		name     string
		key      string
		put      func(f *fixture, key string)
		location string
	}{
		{"cited code", fakeAccessKey(), func(f *fixture, key string) {
			trackCodeWith(f, key)
			f.Step("checkout", "pay")["citations"] = cite("orders/keys.go", "func key(", 3)
		}, payStep},
		{"summary", fakeAccessKey(), setInPay("summary"), payStep},
		{"summary, other kind of key", fakeWebToken(), setInPay("summary"), payStep},
		{"title", fakeAccessKey(), setInPay("title"), payStep},
		{"example", fakeAccessKey(), func(f *fixture, key string) {
			f.Step("checkout", "pay")["examples"].([]object)[0]["result"] = "Shows " + key
		}, payStep},
		{"text to find", fakeAccessKey(), func(f *fixture, key string) {
			trackCodeWith(f, key)
			f.Step("checkout", "pay")["citations"] = cite("orders/keys.go", key, 1)
		}, payStep},
		{"note of the index", fakeAccessKey(), func(f *fixture, key string) {
			f.Index["notes"].([]object)[0]["text"] = "Use " + key
		}, "index.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.put(f, tt.key)
			f.Save()
			report := checkReport(t, f)
			assertKeyIsHidden(t, report, tt.key)
			if len(report.Problems) != 1 {
				t.Fatalf("got %d problems, want 1: %+v", len(report.Problems), report.Problems)
			}
			if got := report.Problems[0]; got.Location != tt.location || !saysSecret(got) {
				t.Errorf("problem %+v is not at %s or does not say that it looks like a secret", got, tt.location)
			}
		})
	}
}

func TestCheckHidesSecretInValueWithOtherMistake(t *testing.T) {
	t.Parallel()
	setInPay := func(field string) func(f *fixture, key string) {
		return func(f *fixture, key string) { f.Step("checkout", "pay")[field] = key }
	}
	tests := []struct {
		name string
		put  func(f *fixture, key string)
		// location is empty when the key is a name and not a text of the page.
		location string
	}{
		{"icon", setInPay("icon"), payStep},
		{"actor", setInPay("actor"), payStep},
		{"kind", setInPay("kind"), payStep},
		{"inner diagram", setInPay("inner"), payStep},
		{"cited file", func(f *fixture, key string) {
			f.Step("checkout", "pay")["citations"] = cite("orders/"+key+".go", "func Pay(", 1)
		}, payStep},
		{"text that is not found", func(f *fixture, key string) {
			f.Step("checkout", "pay")["citations"] = cite("orders/pay.go", key, 1)
		}, payStep},
		{"test that is not found", func(f *fixture, key string) {
			f.Step("checkout", "pay")["tests"] = testRef("orders/pay_test.go", key)
		}, payStep},
		{"link of a note", func(f *fixture, key string) {
			f.Index["notes"].([]object)[0]["link"] = key
		}, "index.json"},
		{"step id", func(f *fixture, key string) {
			f.Step("checkout", "pay")["id"] = key
			f.Arrow("checkout", "pay")["from"] = key
		}, ""},
		{"unknown field", func(f *fixture, key string) {
			f.Step("checkout", "pay")[key] = "x"
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			key := fakeAccessKey()
			f := newFixture(t)
			tt.put(f, key)
			f.Save()
			report := checkReport(t, f)
			assertKeyIsHidden(t, report, key)
			if len(report.Problems) == 0 {
				t.Fatal("got no problems, want at least 1")
			}
			if tt.location == "" {
				return
			}
			for _, p := range report.Problems {
				if p.Location == tt.location && saysSecret(p) {
					return
				}
			}
			t.Errorf("no problem at %s says that the text looks like a secret: %+v", tt.location, report.Problems)
		})
	}
}

func TestCheckAcceptsSecretOutsideTheCitedLines(t *testing.T) {
	t.Parallel()
	key := fakeAccessKey()
	f := newFixture(t)
	trackCodeWith(f, key)
	f.Step("checkout", "pay")["citations"] = cite("orders/keys.go", "func Safe(", 1)
	f.Save()
	report := checkReport(t, f)
	assertKeyIsHidden(t, report, key)
	assertProblems(t, report.Problems, nil)
}
