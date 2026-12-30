package docsite_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type object = map[string]any

const sourceDir = "docs/wiki/source"

// TestMain hides the git settings of the machine from every test. t.Setenv
// cannot do it, because it does not work in parallel tests.
func TestMain(m *testing.M) {
	for name, value := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
	} {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// codeFiles is the fictional repo that the fixture source describes. Every text
// that the source cites is on exactly one line of its file.
var codeFiles = map[string]string{
	"go.mod": "module example.com/acme/orders\n\ngo 1.25\n",
	"orders/cart.go": `package orders

type Cart struct {
	Items []string
}

func (c *Cart) Validate() bool {
	return len(c.Items) > 0
}
`,
	"orders/pay.go": `package orders

import "errors"

var errAlreadyPaid = errors.New("order already paid")

type Service struct {
	paid map[string]bool
}

func (s *Service) Pay(order string) error {
	if s.paid[order] {
		return errAlreadyPaid
	}
	s.paid[order] = true
	return nil
}
`,
	"orders/pay_test.go": `package orders

import "testing"

func TestPayTwice(t *testing.T) {
	s := &Service{paid: map[string]bool{}}
	if err := s.Pay("A-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Pay("A-1"); err == nil {
		t.Fatal("second payment accepted")
	}
}
`,
	"orders/ship.go": `package orders

func (s *Service) Ship(order string) bool {
	return s.paid[order]
}
`,
	"orders/refund.go": `package orders

func (s *Service) Refund(order string) bool {
	if !s.paid[order] {
		return false
	}
	delete(s.paid, order)
	return true
}
`,
}

// fixture is a temporary git repo with a source that has no mistakes. Tests
// change Index or Checkout and then call Save.
type fixture struct {
	t        *testing.T
	Root     string
	Index    object
	Checkout object
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, Root: t.TempDir(), Index: validIndex(), Checkout: validCheckout()}
	for path, content := range codeFiles {
		f.Write(path, content)
	}
	f.Save()

	f.Git("init", "-q")
	f.Git("config", "user.name", "Ada Example")
	f.Git("config", "user.email", "ada@example.com")
	f.Git("config", "core.autocrlf", "false")
	f.Git("add", "-A")
	f.Git("commit", "-q", "-m", "feat: take and ship orders")
	return f
}

func (f *fixture) Git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.Root
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// Write creates or replaces a file. path is relative to the repo and uses "/".
func (f *fixture) Write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.Root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatalf("creating the folder of %s: %v", path, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatalf("writing %s: %v", path, err)
	}
}

// Track writes a file and adds it to git, also when git ignores it.
func (f *fixture) Track(path, content string) {
	f.t.Helper()
	f.Write(path, content)
	f.Git("add", "-f", "--", path)
}

// StageAs adds an entry with this mode to git without looking at the disk. git
// can then have a link on systems that do not allow links.
func (f *fixture) StageAs(mode, objectID, path string) {
	f.t.Helper()
	f.Git("update-index", "--add", "--cacheinfo", mode+","+strings.TrimSpace(objectID)+","+path)
}

// Save writes Index and Checkout to the source folder.
func (f *fixture) Save() {
	f.t.Helper()
	f.WriteSource("index.json", f.Index)
	f.WriteSource("checkout.json", f.Checkout)
}

// ReplaceInSource changes the saved text of a source file, for mistakes that a
// Go map cannot hold. old must appear once.
func (f *fixture) ReplaceInSource(name, old, replacement string) {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.Root, filepath.FromSlash(sourceDir), name))
	if err != nil {
		f.t.Fatalf("reading %s: %v", name, err)
	}
	if n := strings.Count(string(data), old); n != 1 {
		f.t.Fatalf("%s contains %q %d times, want 1", name, old, n)
	}
	f.Write(sourceDir+"/"+name, strings.Replace(string(data), old, replacement, 1))
}

func (f *fixture) WriteSource(name string, content object) {
	f.t.Helper()
	data, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		f.t.Fatalf("encoding %s: %v", name, err)
	}
	f.Write(sourceDir+"/"+name, string(data)+"\n")
}

// Diagram returns "checkout" (the root diagram) or an inner diagram by its id.
func (f *fixture) Diagram(id string) object {
	f.t.Helper()
	if id == "checkout" {
		return f.Checkout["root"].(object)
	}
	d, ok := f.Checkout["inner"].(object)[id].(object)
	if !ok {
		f.t.Fatalf("the fixture has no diagram %q", id)
	}
	return d
}

func (f *fixture) Step(diagram, id string) object {
	f.t.Helper()
	for _, s := range f.Diagram(diagram)["steps"].([]object) {
		if s["id"] == id {
			return s
		}
	}
	f.t.Fatalf("the fixture has no step %q in diagram %q", id, diagram)
	return nil
}

func (f *fixture) Arrow(diagram, from string) object {
	f.t.Helper()
	for _, a := range f.Diagram(diagram)["arrows"].([]object) {
		if a["from"] == from {
			return a
		}
	}
	f.t.Fatalf("the fixture has no arrow from %q in diagram %q", from, diagram)
	return nil
}

func (f *fixture) AddStep(diagram string, step object) {
	f.t.Helper()
	d := f.Diagram(diagram)
	d["steps"] = append(d["steps"].([]object), step)
}

func (f *fixture) AddArrow(diagram string, arrow object) {
	f.t.Helper()
	d := f.Diagram(diagram)
	d["arrows"] = append(d["arrows"].([]object), arrow)
}

func (f *fixture) RemoveArrowsFrom(diagram, from string) {
	f.t.Helper()
	d := f.Diagram(diagram)
	d["arrows"] = slices.DeleteFunc(d["arrows"].([]object), func(a object) bool {
		return a["from"] == from
	})
}

func cite(file, find string, lines int) []object {
	return []object{{"file": file, "find": find, "lines": lines}}
}

func validIndex() object {
	return object{
		"title":       "Orders",
		"description": "Takes and ships orders.",
		"language":    "en",
		"actors": []object{
			{"id": "customer", "label": "Customer", "icon": "hand", "highlight": true},
			{"id": "service", "label": "Order service", "icon": "cpu"},
		},
		"areas": []object{{
			"title": "Sales", "colour": "green",
			"processes": []object{
				{"id": "checkout", "title": "Checkout", "description": "From cart to delivery", "icon": "workflow"},
				{"id": "returns", "title": "Returns", "description": "Not written yet", "icon": "undo-2"},
			},
		}},
		"path": object{"title": "How an order is made", "items": []object{
			{"label": "Pay", "icon": "credit-card", "colour": "blue", "actor": "customer", "link": "checkout/checkout/pay"},
		}},
		"notes": []object{
			{"title": "One payment", "text": "An order is paid once.", "link": "checkout/checkout/pay"},
		},
		"rules": object{
			"title": "Rules", "description": "What always holds.", "icon": "scale",
			"groups": []object{{
				"title": "Payments", "description": "Rules about money.", "colour": "red", "icon": "shield-check",
				"items": []object{{"text": "An order is never paid twice.", "link": "checkout/checkout/pay"}},
			}},
		},
	}
}

// validCheckout draws this root diagram, with the inner diagram "refund" behind
// the step "pay":
//
//	row 0: cart
//	row 2: pay   ship
//	row 4: done
func validCheckout() object {
	return object{
		"root": object{
			"title": "Checkout", "intro": "How an order is paid and shipped.", "colour": "green", "icon": "workflow",
			"steps": []object{
				{
					"id": "cart", "row": 0, "column": 0, "kind": "decision", "actor": "service",
					"icon": "list-checks", "title": "Is the cart valid?", "summary": "An empty cart is refused.",
					"citations": cite("orders/cart.go", "func (c *Cart) Validate(", 3),
				},
				{
					"id": "pay", "row": 2, "column": 0, "kind": "action", "actor": "customer",
					"icon": "credit-card", "title": "Pay", "summary": "The customer pays the order.",
					"inner": "refund", "rule": "An order is paid once.", "warning": "A second payment is refused.",
					"note": "Paid orders are kept in memory.",
					"examples": []object{
						{"situation": "First payment", "result": "Accepted", "tone": "good"},
						{"situation": "Second payment", "result": "Refused", "tone": "bad"},
						{"situation": "No payment yet", "result": "The order waits"},
					},
					"symbol":    "Service.Pay",
					"citations": cite("orders/pay.go", "func (s *Service) Pay(", 7),
					"tests": []object{
						{"file": "orders/pay_test.go", "name": "TestPayTwice", "title": "Refuses a second payment"},
					},
				},
				{
					"id": "ship", "row": 2, "column": 1, "kind": "action", "actor": "service",
					"icon": "package", "title": "Ship", "summary": "Paid orders are shipped.",
					"symbol":    "Service.Ship",
					"citations": cite("orders/ship.go", "func (s *Service) Ship(", 3),
				},
				{
					"id": "done", "row": 4, "column": 0, "kind": "end",
					"icon": "flag", "title": "Order complete", "summary": "Nothing more to do.",
				},
			},
			"arrows": []object{
				{"from": "cart", "to": "pay", "route": "down", "label": "valid"},
				{"from": "cart", "to": "ship", "route": "right", "lane": 1, "label": "already paid"},
				{"from": "pay", "to": "done", "route": "down"},
				{"from": "ship", "to": "done", "route": "right", "lane": 2},
			},
		},
		"inner": object{
			"refund": object{
				"title": "Refund", "intro": "How a payment is returned.", "colour": "amber", "icon": "undo-2",
				"steps": []object{
					{
						"id": "ask", "row": 0, "column": 0, "kind": "decision", "actor": "service",
						"icon": "circle-question-mark", "title": "Was it paid?", "summary": "Only paid orders are refunded.",
						"symbol":    "Service.Refund",
						"citations": cite("orders/refund.go", "func (s *Service) Refund(", 7),
					},
					{
						"id": "refused", "row": 0, "column": 1, "kind": "stop",
						"icon": "circle-x", "title": "No refund", "summary": "The order was not paid.",
						"citations": cite("orders/refund.go", "return false", 1),
					},
					{
						"id": "returned", "row": 1, "column": 0, "kind": "end",
						"icon": "check", "title": "Money returned", "summary": "The payment is removed.",
					},
				},
				"arrows": []object{
					{"from": "ask", "to": "refused", "route": "across", "label": "no"},
					{"from": "ask", "to": "returned", "route": "down", "label": "yes"},
				},
			},
		},
	}
}
