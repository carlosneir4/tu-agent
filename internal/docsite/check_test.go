package docsite_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/carlosneir4/tu-agent/internal/docsite"
)

func check(t *testing.T, f *fixture) []docsite.Problem {
	t.Helper()
	report, err := docsite.Check(t.Context(), f.Root)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return report.Problems
}

func onlyProblem(t *testing.T, f *fixture) docsite.Problem {
	t.Helper()
	problems := check(t, f)
	if len(problems) != 1 {
		t.Fatalf("got %d problems, want exactly 1: %+v", len(problems), problems)
	}
	return problems[0]
}

func TestCheckAcceptsCorrectSource(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if problems := check(t, f); len(problems) != 0 {
		t.Errorf("a correct source has problems: %+v", problems)
	}
}

func TestCheckListsAllMistakesInOneRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	delete(f.Step("checkout", "pay"), "actor")
	delete(f.Step("checkout", "ship"), "citations")
	f.Save()

	report, err := docsite.Check(t.Context(), f.Root)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(report.Problems) != 2 {
		t.Fatalf("got %d problems, want 2: %+v", len(report.Problems), report.Problems)
	}

	lines := strings.Split(report.Format(), "\n")
	for _, location := range []string{"checkout/checkout/pay", "checkout/checkout/ship"} {
		count := 0
		for _, line := range lines {
			if strings.Contains(line, location) {
				count++
			}
		}
		if count != 1 {
			t.Errorf("Format() has %d lines for %s, want 1:\n%s", count, location, report.Format())
		}
	}
}

func TestCheckRejectsBrokenStructure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		mistake  func(f *fixture)
		location string
	}{
		{
			name: "two steps have the same id",
			mistake: func(f *fixture) {
				f.AddStep("checkout", object{
					"id": "pay", "row": 3, "column": 1, "kind": "action", "actor": "customer",
					"icon": "credit-card", "title": "Pay again", "summary": "A repeated id.",
					"citations": cite("orders/pay.go", "func (s *Service) Pay(", 7),
				})
			},
			location: "checkout/checkout/pay",
		},
		{
			name: "an arrow goes to a missing step",
			mistake: func(f *fixture) {
				f.AddArrow("checkout", object{"from": "pay", "to": "gone", "route": "down"})
			},
			location: "checkout/checkout/pay",
		},
		{
			name: "a step opens a missing inner diagram",
			mistake: func(f *fixture) {
				delete(f.Checkout["inner"].(object), "refund")
			},
			location: "checkout/checkout/pay",
		},
		{
			name: "an action has no arrow going out",
			mistake: func(f *fixture) {
				f.RemoveArrowsFrom("checkout", "pay")
			},
			location: "checkout/checkout/pay",
		},
		{
			name: "two steps are in the same cell",
			mistake: func(f *fixture) {
				f.Step("checkout", "ship")["column"] = 0
			},
			location: "checkout/checkout/ship",
		},
		{
			name: "no step opens an inner diagram",
			mistake: func(f *fixture) {
				delete(f.Step("checkout", "pay"), "inner")
			},
			location: "checkout/refund",
		},
		{
			name: "a rule links to a missing step",
			mistake: func(f *fixture) {
				group := f.Index["rules"].(object)["groups"].([]object)[0]
				group["items"].([]object)[0]["link"] = "checkout/checkout/gone"
			},
			location: "index.json",
		},
		{
			name: "a process file is not listed in the index",
			mistake: func(f *fixture) {
				f.WriteSource("chekout.json", validCheckout())
			},
			location: "chekout.json",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.mistake(f)
			f.Save()
			if got := onlyProblem(t, f); got.Location != tt.location {
				t.Errorf("location = %q, want %q (message: %s)", got.Location, tt.location, got.Message)
			}
		})
	}
}

func TestCheckRejectsValuesOutsideTheAllowedList(t *testing.T) {
	t.Parallel()
	const step = "checkout/checkout/pay"
	tests := []struct {
		field    string
		value    string
		mistake  func(f *fixture)
		location string
		// The message must contain every text of at least one of these groups.
		help [][]string
	}{
		{
			field: "icon", value: "rocketship", location: step,
			mistake: func(f *fixture) { f.Step("checkout", "pay")["icon"] = "rocketship" },
			help:    [][]string{{"repo-docs.md"}, {"credit-card", "workflow", "shield-check"}},
		},
		{
			field: "actor", value: "nobody", location: step,
			mistake: func(f *fixture) { f.Step("checkout", "pay")["actor"] = "nobody" },
			help:    [][]string{{"index.json"}, {"customer", "service"}},
		},
		{
			field: "kind", value: "loop", location: step,
			mistake: func(f *fixture) { f.Step("checkout", "pay")["kind"] = "loop" },
			help:    [][]string{{"action", "decision", "stop", "end"}},
		},
		{
			field: "route", value: "diagonal", location: step,
			mistake: func(f *fixture) { f.Arrow("checkout", "pay")["route"] = "diagonal" },
			help:    [][]string{{"down", "across", "left", "right", "elbow"}},
		},
		{
			field: "lane", value: "3", location: step,
			mistake: func(f *fixture) {
				arrow := f.Arrow("checkout", "pay")
				arrow["route"] = "left"
				arrow["lane"] = 3
			},
			help: [][]string{{"1", "2"}},
		},
		{
			field: "example tone", value: "angry", location: step,
			mistake: func(f *fixture) {
				f.Step("checkout", "pay")["examples"].([]object)[0]["tone"] = "angry"
			},
			help: [][]string{{"good", "bad"}},
		},
		{
			field: "colour family", value: "pinkish", location: "checkout/checkout",
			mistake: func(f *fixture) { f.Diagram("checkout")["colour"] = "pinkish" },
			help:    [][]string{{"blue", "amber", "red", "green", "orange", "teal", "violet"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.mistake(f)
			f.Save()

			got := onlyProblem(t, f)
			if got.Location != tt.location {
				t.Errorf("location = %q, want %q", got.Location, tt.location)
			}
			if !strings.Contains(got.Message, tt.value) {
				t.Errorf("message %q does not name the value %q", got.Message, tt.value)
			}
			for _, group := range tt.help {
				if containsAll(got.Message, group) {
					return
				}
			}
			t.Errorf("message %q does not say which values are valid; want all of one of %q", got.Message, tt.help)
		})
	}
}

func TestCheckReportsEveryMisspelledField(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.Step("checkout", "pay")["sumary"] = "The customer pays."
	f.Step("refund", "ask")["warnnig"] = "Only once."
	f.Save()

	problems := check(t, f)
	if len(problems) != 2 {
		t.Fatalf("got %d problems, want 2: %+v", len(problems), problems)
	}
	for field, location := range map[string]string{
		"sumary":  "checkout/checkout/pay",
		"warnnig": "checkout/refund/ask",
	} {
		found := false
		for _, p := range problems {
			if p.Location == location && strings.Contains(p.Message, field) {
				found = true
			}
		}
		if !found {
			t.Errorf("no problem names the field %q at %s: %+v", field, location, problems)
		}
	}
}

func TestCheckRejectsArrowBehindAnotherStep(t *testing.T) {
	t.Parallel()
	type cell struct{ row, column int }
	tests := []struct {
		name, route    string
		from, to, step cell
	}{
		{name: "down", route: "down", from: cell{0, 0}, to: cell{2, 0}, step: cell{1, 0}},
		{name: "elbow", route: "elbow", from: cell{1, 1}, to: cell{3, 0}, step: cell{3, 1}},
		{name: "elbow going up", route: "elbow", from: cell{3, 1}, to: cell{1, 0}, step: cell{1, 1}},
		{name: "left", route: "left", from: cell{2, 1}, to: cell{0, 0}, step: cell{2, 0}},
		{name: "right", route: "right", from: cell{1, 0}, to: cell{4, 0}, step: cell{4, 1}},
	}
	place := func(step object, c cell) object {
		step["row"], step["column"] = c.row, c.column
		return step
	}
	for _, tt := range tests {
		// draw leaves three steps: an arrow from "pay" to "done", and "ship".
		draw := func(t *testing.T, ship cell) *fixture {
			f := newFixture(t)
			blocker := place(f.Step("checkout", "ship"), ship)
			blocker["kind"] = "stop"
			root := f.Diagram("checkout")
			root["steps"] = []object{
				place(f.Step("checkout", "pay"), tt.from),
				blocker,
				place(f.Step("checkout", "done"), tt.to),
			}
			root["arrows"] = []object{{"from": "pay", "to": "done", "route": tt.route}}
			f.Save()
			return f
		}
		t.Run(tt.name+" with a step in the way", func(t *testing.T) {
			t.Parallel()
			got := onlyProblem(t, draw(t, tt.step))
			if text := got.Location + " " + got.Message; !containsAll(text, []string{"pay", "done", "ship"}) {
				t.Errorf("problem %q does not name the arrow pay-done and the step ship", text)
			}
		})
		t.Run(tt.name+" with a free way", func(t *testing.T) {
			t.Parallel()
			if problems := check(t, draw(t, cell{9, 0})); len(problems) != 0 {
				t.Errorf("an arrow with nothing in its way has problems: %+v", problems)
			}
		})
	}
}

func TestCheckFailsWithoutSourceFolder(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if err := os.RemoveAll(filepath.Join(f.Root, "docs")); err != nil {
		t.Fatal(err)
	}
	_, err := docsite.Check(t.Context(), f.Root)
	if err == nil || !strings.Contains(err.Error(), sourceDir) {
		t.Errorf("error = %v, want one that names %s", err, sourceDir)
	}
}

func containsAll(text string, wanted []string) bool {
	for _, w := range wanted {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func TestCheckRejectsOtherInvalidContent(t *testing.T) {
	t.Parallel()
	const pay = "checkout/checkout/pay"
	tests := []struct {
		name    string
		mistake func(f *fixture)
		// want maps each expected location to a text that its message contains.
		want map[string]string
	}{
		{"unknown field in the index", func(f *fixture) {
			f.Index["langauge"] = "en"
		}, map[string]string{"index.json": "langauge"}},
		{"unknown field in an arrow", func(f *fixture) {
			f.Arrow("checkout", "pay")["lable"] = "paid"
		}, map[string]string{pay: "lable"}},
		{"unknown field in a citation", func(f *fixture) {
			f.Step("checkout", "pay")["citations"].([]object)[0]["lnies"] = 7
		}, map[string]string{pay: "lnies"}},
		{"unknown field in an example", func(f *fixture) {
			f.Step("checkout", "pay")["examples"].([]object)[0]["resutl"] = "Accepted"
		}, map[string]string{pay: "resutl"}},

		{"across to a different row", func(f *fixture) {
			f.Arrow("checkout", "pay")["route"] = "across"
		}, map[string]string{pay: "across"}},
		{"down to a higher row", func(f *fixture) {
			f.AddArrow("checkout", object{"from": "pay", "to": "cart", "route": "down"})
		}, map[string]string{pay: "down"}},
		{"down to the other column", func(f *fixture) {
			arrow := f.Arrow("checkout", "ship")
			arrow["route"] = "down"
			delete(arrow, "lane")
		}, map[string]string{"checkout/checkout/ship": "down"}},
		{"second lane on a route without lanes", func(f *fixture) {
			f.Arrow("checkout", "pay")["lane"] = 2
		}, map[string]string{pay: "lane"}},

		{"step id with other characters", func(f *fixture) {
			f.Step("refund", "refused")["id"] = "Not_Paid"
			f.Arrow("refund", "ask")["to"] = "Not_Paid"
		}, map[string]string{"checkout/refund/Not_Paid": "Not_Paid"}},
		{"process id that leaves the folder", setProcessID("../returns"),
			map[string]string{"index.json": "../returns"}},
		{"process id index is reserved", setProcessID("index"),
			map[string]string{"index.json": "index"}},
		{"process id fingerprints is reserved", setProcessID("fingerprints"),
			map[string]string{"index.json": "fingerprints"}},

		{"path links to a missing step", func(f *fixture) {
			f.Index["path"].(object)["items"].([]object)[0]["link"] = "checkout/checkout/gone"
		}, map[string]string{"index.json": "checkout/checkout/gone"}},
		{"note links to a missing step", func(f *fixture) {
			f.Index["notes"].([]object)[0]["link"] = "checkout/checkout/gone"
		}, map[string]string{"index.json": "checkout/checkout/gone"}},

		{"loop of diagrams that the root does not reach", func(f *fixture) {
			inner := f.Checkout["inner"].(object)
			inner["audit"] = diagramThatOpens("review")
			inner["review"] = diagramThatOpens("audit")
		}, map[string]string{"checkout/audit": "", "checkout/review": ""}},
		{"malformed file does not hide mistakes in another file", func(f *fixture) {
			f.Write(sourceDir+"/returns.json", `{"root": `)
			delete(f.Step("checkout", "pay"), "actor")
		}, map[string]string{"returns.json": "", pay: "actor"}},
		{"step without a title", func(f *fixture) {
			delete(f.Step("checkout", "pay"), "title")
		}, map[string]string{pay: "title"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.mistake(f)
			f.Save()

			assertProblems(t, checkInTime(t, f), tt.want)
		})
	}
}

func TestCheckAcceptsLoopOfDiagramsReachableFromRoot(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.Step("refund", "ask")["inner"] = "audit"
	f.Checkout["inner"].(object)["audit"] = diagramThatOpens("refund")
	f.Save()
	if problems := checkInTime(t, f); len(problems) != 0 {
		t.Errorf("a loop that the root reaches has problems: %+v", problems)
	}
}

func TestCheckKeepsCheckingAfterWrongType(t *testing.T) {
	t.Parallel()
	const (
		pay  = "checkout/checkout/pay"
		ship = "checkout/checkout/ship"
	)
	tests := []struct {
		name    string
		mistake func(f *fixture)
		want    map[string]string
	}{
		{"actor field in the index", func(f *fixture) {
			f.Index["actors"].([]object)[0]["highlight"] = "yes"
			delete(f.Step("checkout", "ship"), "actor")
		}, map[string]string{"index.json": "highlight", ship: "actor"}},
		{"row of a step", func(f *fixture) {
			f.Step("checkout", "pay")["row"] = "0"
			delete(f.Step("checkout", "ship"), "actor")
		}, map[string]string{pay: "row", ship: "actor"}},
		{"all the actors", func(f *fixture) {
			f.Index["actors"] = "x"
			delete(f.Step("checkout", "ship"), "actor")
		}, map[string]string{"index.json": "actors", ship: "actor"}},
		{"all the steps of an inner diagram", func(f *fixture) {
			f.Diagram("refund")["steps"] = object{}
			delete(f.Step("checkout", "ship"), "actor")
		}, map[string]string{"checkout/refund": "steps", ship: "actor"}},
		{"all the steps of the root diagram", func(f *fixture) {
			f.Diagram("checkout")["steps"] = object{}
		}, map[string]string{"checkout/checkout": "steps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.mistake(f)
			f.Save()
			assertProblems(t, checkInTime(t, f), tt.want)
		})
	}
}

// setProcessID changes the id of the second process of the index.
func setProcessID(id string) func(f *fixture) {
	return func(f *fixture) {
		area := f.Index["areas"].([]object)[0]
		area["processes"].([]object)[1]["id"] = id
	}
}

func TestCheckKeepsCheckingAfterReservedProcessID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"index", "fingerprints"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			setProcessID(id)(f)
			f.Index["title"] = ""
			f.Step("checkout", "ship")["actor"] = "nobody"
			f.Save()
			problems := checkInTime(t, f)
			if len(problems) != 3 {
				t.Errorf("got %d problems, want 3: %+v", len(problems), problems)
			}
			for location, texts := range map[string][]string{
				"index.json":             {"reserved", `"title" is missing`},
				"checkout/checkout/ship": {"nobody"},
			} {
				for _, text := range texts {
					if !slices.ContainsFunc(problems, func(p docsite.Problem) bool {
						return p.Location == location && strings.Contains(p.Message, text)
					}) {
						t.Errorf("no problem at %s that contains %q: %+v", location, text, problems)
					}
				}
			}
		})
	}
}

func TestCheckDoesNotUseTheValueOfAnUnknownField(t *testing.T) {
	t.Parallel()
	const ship = "checkout/checkout/ship"
	f := newFixture(t)
	step := f.Step("checkout", "pay")
	delete(step, "rule")
	step["rules"] = []string{"a"}
	delete(f.Step("checkout", "ship"), "actor")
	f.Save()

	problems := check(t, f)
	assertProblems(t, problems, map[string]string{"checkout/checkout/pay": "rules", ship: "actor"})
	for _, p := range problems {
		if strings.Contains(p.Message, "must be") {
			t.Errorf("the type of an unknown field was checked: %+v", p)
		}
	}
}

func TestCheckDoesNotGuessMisspelledField(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	step := f.Step("checkout", "pay")
	step["titel"] = step["title"]
	delete(step, "title")
	f.Save()

	named := false
	problems := check(t, f)
	for _, p := range problems {
		if p.Location != "checkout/checkout/pay" {
			t.Errorf("unexpected problem: %+v", p)
		}
		if strings.Contains(p.Message, "did you mean") {
			t.Errorf("the message guesses a field: %q", p.Message)
		}
		named = named || strings.Contains(p.Message, "titel")
	}
	if !named {
		t.Errorf("no problem names the field \"titel\": %+v", problems)
	}
}

func TestCheckRejectsUnusualContent(t *testing.T) {
	t.Parallel()
	const pay = "checkout/checkout/pay"
	setPathLink := func(link string) func(f *fixture) {
		return func(f *fixture) {
			f.Index["path"].(object)["items"].([]object)[0]["link"] = link
		}
	}
	tests := []struct {
		name string
		// mistake changes the content before it is saved, and damage changes
		// the saved files.
		mistake func(f *fixture)
		damage  func(f *fixture)
		want    map[string]string
	}{
		{name: "process file is a folder", damage: func(f *fixture) {
			file := filepath.Join(f.Root, filepath.FromSlash(sourceDir), "checkout.json")
			if err := os.Remove(file); err != nil {
				f.t.Fatal(err)
			}
			if err := os.Mkdir(file, 0o755); err != nil {
				f.t.Fatal(err)
			}
		}, want: map[string]string{"checkout.json": ""}},
		{name: "negative row", mistake: func(f *fixture) {
			f.Step("checkout", "pay")["row"] = -1
		}, want: map[string]string{pay: "row"}},
		{name: "repeated actor id", mistake: func(f *fixture) {
			f.Index["actors"] = append(f.Index["actors"].([]object),
				object{"id": "customer", "label": "Buyer", "icon": "hand"})
		}, want: map[string]string{"index.json": "customer"}},
		{name: "repeated field", damage: func(f *fixture) {
			f.ReplaceInSource("checkout.json", `"title": "Pay"`, `"title": "Pay", "title": "Pay"`)
		}, want: map[string]string{pay: "title"}},
		{name: "link to a missing process", mistake: setPathLink("gone/gone/pay"),
			want: map[string]string{"index.json": "gone/gone/pay"}},
		{name: "link to a missing diagram", mistake: setPathLink("checkout/gone/pay"),
			want: map[string]string{"index.json": "checkout/gone/pay"}},
		{name: "byte order mark", damage: func(f *fixture) {
			data, err := json.Marshal(f.Checkout)
			if err != nil {
				f.t.Fatal(err)
			}
			f.Write(sourceDir+"/checkout.json", "\ufeff"+string(data))
		}, want: map[string]string{"checkout.json": "BOM"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if tt.mistake != nil {
				tt.mistake(f)
			}
			f.Save()
			if tt.damage != nil {
				tt.damage(f)
			}
			assertProblems(t, checkInTime(t, f), tt.want)
		})
	}
}

func TestFormatKeepsOneLineForEachProblem(t *testing.T) {
	t.Parallel()
	// Both ids are invalid in the same way, so the reports have the same lines.
	countLines := func(id string) int {
		f := newFixture(t)
		f.Step("refund", "refused")["id"] = id
		f.Arrow("refund", "ask")["to"] = id
		f.Save()
		report, err := docsite.Check(t.Context(), f.Root)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if len(report.Problems) != 1 {
			t.Fatalf("got %d problems for the id %q, want 1: %+v", len(report.Problems), id, report.Problems)
		}
		text := report.Format()
		if strings.ContainsAny(text, "\r\x1b") {
			t.Errorf("Format() keeps control characters: %q", text)
		}
		return strings.Count(text, "\n")
	}
	if got, want := countLines("not\npaid\r\x1b"), countLines("not_paid"); got != want {
		t.Errorf("Format() has %d lines, want %d", got, want)
	}
}

func TestCheckFailsInBareRepository(t *testing.T) {
	t.Parallel()
	f := &fixture{t: t, Root: t.TempDir()}
	f.Git("init", "-q", "--bare")
	_, err := docsite.Check(t.Context(), f.Root)
	if err == nil || !strings.Contains(err.Error(), "work tree") {
		t.Errorf("error = %v, want one that says there is no work tree", err)
	}
}

// assertProblems expects one problem at each location of want, with a message
// that contains the text, and no other problem.
func assertProblems(t *testing.T, problems []docsite.Problem, want map[string]string) {
	t.Helper()
	if len(problems) != len(want) {
		t.Errorf("got %d problems, want %d: %+v", len(problems), len(want), problems)
	}
	for location, text := range want {
		if !slices.ContainsFunc(problems, func(p docsite.Problem) bool {
			return p.Location == location && strings.Contains(p.Message, text)
		}) {
			t.Errorf("no problem at %s that contains %q: %+v", location, text, problems)
		}
	}
}

func diagramThatOpens(inner string) object {
	return object{
		"title": "Look at the order", "intro": "How an order is reviewed.", "colour": "teal", "icon": "eye",
		"steps": []object{
			{
				"id": "look", "row": 0, "column": 0, "kind": "action", "actor": "service", "inner": inner,
				"icon": "eye", "title": "Look", "summary": "The service reads the order.",
				"citations": cite("orders/refund.go", "func (s *Service) Refund(", 7),
			},
			{"id": "seen", "row": 1, "column": 0, "kind": "end", "icon": "check", "title": "Seen", "summary": "Nothing more to do."},
		},
		"arrows": []object{{"from": "look", "to": "seen", "route": "down"}},
	}
}

// checkInTime fails instead of waiting for ever when Check follows a loop.
func checkInTime(t *testing.T, f *fixture) []docsite.Problem {
	t.Helper()
	type result struct {
		report *docsite.CheckReport
		err    error
	}
	done := make(chan result, 1)
	go func() {
		report, err := docsite.Check(t.Context(), f.Root)
		done <- result{report, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("Check: %v", r.err)
		}
		return r.report.Problems
	case <-time.After(30 * time.Second):
		t.Fatal("Check did not finish in 30 seconds")
		return nil
	}
}
