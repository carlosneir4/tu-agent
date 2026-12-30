// Package docsite checks and builds the documentation site of a repository.
package docsite

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/carlosneir4/tu-agent/internal/codegen"
)

var (
	kinds   = []string{"action", "decision", "stop", "end"}
	tones   = []string{"good", "bad"}
	colours = []string{"blue", "amber", "red", "green", "orange", "teal", "violet"}
	routes  = []string{"down", "across", "left", "right", "elbow"}
)

//go:embed site/icons.json
var iconsJSON []byte

// Problem is one mistake in the documentation source.
type Problem struct {
	Location string
	Message  string
}

// CheckReport is the result of Check.
type CheckReport struct {
	Problems []Problem
}

// Format returns the report as text, with one line for each problem.
func (r *CheckReport) Format() string {
	if len(r.Problems) == 0 {
		return "No problems in " + sourceDir + ".\n"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Problems in %s: %d\n", sourceDir, len(r.Problems))
	for _, p := range r.Problems {
		fmt.Fprintf(&sb, "- %s\n", oneLine(p.Location+": "+p.Message))
	}
	return sb.String()
}

// oneLine removes control characters: authored ids and file names can have them.
func oneLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

// Check lists the mistakes in the documentation source of the repo at root, and
// where it does not match the code. Its error means that the check could not
// run, not that the source has mistakes.
func Check(ctx context.Context, root string) (*CheckReport, error) {
	if err := requireWorkTree(ctx, root); err != nil {
		return nil, fmt.Errorf("docsite.Check: %w", err)
	}
	icons := map[string]string{}
	if err := json.Unmarshal(iconsJSON, &icons); err != nil {
		return nil, fmt.Errorf("docsite.Check: reading the icons: %w", err)
	}
	src, err := readSource(root)
	if err != nil {
		return nil, fmt.Errorf("docsite.Check: %w", err)
	}
	files, err := openRepoFiles(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("docsite.Check: %w", err)
	}
	problems := checkSource(src, icons, files)
	if err := files.close(); err != nil {
		return nil, fmt.Errorf("docsite.Check: %w", err)
	}
	return &CheckReport{Problems: hideSecrets(problems)}, nil
}

// hideSecrets is the last step of every report. The decoder already removes
// secret values, but ids, field names and file names can still reach a problem.
func hideSecrets(problems []Problem) []Problem {
	hidden := make([]Problem, 0, len(problems))
	for _, p := range problems {
		if showsSecret(p.Location) {
			p.Location = hiddenLocation(p.Location)
		}
		if showsSecret(p.Message) {
			p.Message = "a name or a value here looks like a secret, so it is not shown"
		}
		hidden = append(hidden, p)
	}
	return hidden
}

// showsSecret also looks at the text without backslashes, because a quoted
// value has them and the detector would not see the secret.
func showsSecret(text string) bool {
	return codegen.ContentLikelySecret(text) ||
		codegen.ContentLikelySecret(strings.ReplaceAll(text, `\`, ""))
}

// hiddenLocation keeps the process id when it is not part of the secret.
func hiddenLocation(location string) string {
	const hidden = "(hidden)"
	processID, _, inside := strings.Cut(location, "/")
	if !inside || showsSecret(processID) {
		return hidden
	}
	return processID + "/" + hidden
}

func checkSource(src *source, icons map[string]string, files *repoFiles) []Problem {
	c := &checker{source: src, icons: icons, files: files, problemList: src.indexProblems}
	c.actorsLost = c.bad.anyHas(place{indexFile, "actors"}, len(src.index.Actors), "id")
	for _, a := range src.index.Actors {
		c.actors = append(c.actors, a.ID)
	}

	c.checkIndex(&src.index)
	all := c.problemList
	for _, p := range src.processes {
		c.problemList = p.problems
		if p.content != nil {
			c.checkProcess(p.id, p.content)
			sortByPlace(c.problemList, p.id, p.content)
		}
		all = append(all, c.problemList...)
	}
	for _, name := range src.unlisted {
		all = append(all, Problem{name, "no process in " + indexFile + " has this file name"})
	}
	return all
}

// sortByPlace puts the problems of a process in the order of its file.
func sortByPlace(problems []Problem, id string, p *process) {
	order := map[string]int{id + ".json": 0}
	addPlace := func(location string) {
		if _, ok := order[location]; !ok {
			order[location] = len(order)
		}
	}
	for _, d := range p.diagrams(id) {
		at := place{location: id + "/" + d.id}
		addPlace(at.location)
		for _, s := range d.Steps {
			addPlace(at.stepPlace(s.ID).location)
		}
		for _, a := range d.Arrows {
			addPlace(at.arrowPlace(a.From).location)
		}
	}
	slices.SortStableFunc(problems, func(a, b Problem) int {
		return order[a.Location] - order[b.Location]
	})
}

// diagrams returns the root diagram, which has the id of the process, and then
// the inner ones.
func (p *process) diagrams(id string) []namedDiagram {
	if p.Root == nil {
		return p.Inner
	}
	return append([]namedDiagram{{id, p.Root}}, p.Inner...)
}

type problemList []Problem

func (l *problemList) add(location, format string, args ...any) {
	*l = append(*l, Problem{location, fmt.Sprintf(format, args...)})
}

func missingMessage(at place) string {
	return fmt.Sprintf("%q is missing", at.path)
}

func idMessage(at place, id string) string {
	return fmt.Sprintf("%s %q is not valid; use only lowercase letters, digits and \"-\"", at.path, id)
}

func joinWords(words []string) string { return strings.Join(words, ", ") }

// present reports a missing value, but not one that has the wrong type.
func (c *checker) present(at place, ok bool) bool {
	if !ok && !c.bad.has(at) {
		c.add(at.location, "%s", missingMessage(at))
	}
	return ok
}

func (c *checker) required(at place, value string) bool {
	return c.present(at, strings.TrimSpace(value) != "")
}

func (c *checker) oneOf(at place, value string, allowed []string) bool {
	if !c.required(at, value) {
		return false
	}
	if !slices.Contains(allowed, value) {
		c.add(at.location, "%s %q is not valid; use one of: %s", at.path, value, joinWords(allowed))
		return false
	}
	return true
}

func (c *checker) checkID(at place, id string) {
	if c.required(at, id) && !validID.MatchString(id) {
		c.add(at.location, "%s", idMessage(at, id))
	}
}

type checker struct {
	*source
	problemList
	icons      map[string]string
	files      *repoFiles
	actors     []string
	actorsLost bool
}

func (c *checker) checkIcon(at place, name string) {
	if !c.required(at, name) {
		return
	}
	if _, ok := c.icons[name]; !ok {
		c.add(at.location, "%s %q does not exist; docs/repo-docs.md lists the valid names", at.path, name)
	}
}

func (c *checker) checkActor(at place, id string) {
	if id != "" && !c.actorsLost && !slices.Contains(c.actors, id) {
		c.add(at.location, "%s %q is not one of the actors in %s", at.path, id, indexFile)
	}
}

func (c *checker) checkIndex(idx *index) {
	top := place{location: indexFile}
	c.required(top.field("title"), idx.Title)
	c.required(top.field("description"), idx.Description)
	c.checkActors(top.field("actors"), idx.Actors)
	for i, a := range idx.Areas {
		at := top.field("areas").item(i)
		c.required(at.field("title"), a.Title)
		c.oneOf(at.field("colour"), a.Colour, colours)
		for j, p := range a.Processes {
			at := at.field("processes").item(j)
			c.required(at.field("title"), p.Title)
			c.required(at.field("description"), p.Description)
			c.checkIcon(at.field("icon"), p.Icon)
		}
	}
	if idx.Path != nil {
		c.checkPath(top.field("path"), idx.Path)
	}
	for i, n := range idx.Notes {
		at := top.field("notes").item(i)
		c.required(at.field("title"), n.Title)
		c.required(at.field("text"), n.Text)
		c.checkLink(at.field("link"), n.Link)
	}
	if idx.Rules != nil {
		c.checkRules(top.field("rules"), idx.Rules)
	}
}

func (c *checker) checkActors(list place, actors []actor) {
	count := map[string]int{}
	for i, a := range actors {
		at := list.item(i)
		count[a.ID]++
		switch {
		case a.ID == "" || count[a.ID] == 1:
			c.checkID(at.field("id"), a.ID)
		case count[a.ID] == 2:
			c.add(at.location, "%s %q is repeated", at.field("id").path, a.ID)
		}
		c.required(at.field("label"), a.Label)
		c.checkIcon(at.field("icon"), a.Icon)
	}
}

func (c *checker) checkPath(at place, p *pathStrip) {
	c.required(at.field("title"), p.Title)
	for i, item := range p.Items {
		at := at.field("items").item(i)
		c.required(at.field("label"), item.Label)
		c.checkIcon(at.field("icon"), item.Icon)
		c.oneOf(at.field("colour"), item.Colour, colours)
		c.checkActor(at.field("actor"), item.Actor)
		c.checkLink(at.field("link"), item.Link)
	}
}

func (c *checker) checkRules(at place, r *rules) {
	c.required(at.field("title"), r.Title)
	c.required(at.field("description"), r.Description)
	c.checkIcon(at.field("icon"), r.Icon)
	for i, g := range r.Groups {
		at := at.field("groups").item(i)
		c.required(at.field("title"), g.Title)
		c.required(at.field("description"), g.Description)
		c.oneOf(at.field("colour"), g.Colour, colours)
		c.checkIcon(at.field("icon"), g.Icon)
		for j, item := range g.Items {
			at := at.field("items").item(j)
			c.required(at.field("text"), item.Text)
			if c.required(at.field("link"), item.Link) {
				c.checkLink(at.field("link"), item.Link)
			}
		}
	}
}

// checkLink accepts "process", "process/diagram" and "process/diagram/step".
func (c *checker) checkLink(at place, link string) {
	if link == "" {
		return
	}
	for _, p := range c.processes {
		if link != p.id && !strings.HasPrefix(link, p.id+"/") {
			continue
		}
		if reason := c.missingTarget(p, strings.TrimPrefix(link, p.id)); reason != "" {
			c.add(at.location, "%s %q is not valid: %s", at.path, link, reason)
		}
		return
	}
	if !c.processesLost {
		c.add(at.location, "%s %q is not valid: the process does not exist", at.path, link)
	}
}

// missingTarget says what is missing for "", "/diagram" or "/diagram/step".
func (c *checker) missingTarget(p processFile, rest string) string {
	if rest == "" || p.rejected {
		return ""
	}
	if p.content == nil {
		return "the process has no file yet, so only the process itself can be linked"
	}
	diagramID, stepID, hasStep := strings.Cut(rest[1:], "/")
	diagrams := p.content.diagrams(p.id)
	i := slices.IndexFunc(diagrams, func(d namedDiagram) bool { return d.id == diagramID })
	if i < 0 {
		list := "inner"
		if diagramID == p.id {
			list = "root"
		}
		if c.bad.has(place{p.id + ".json", list}) {
			return ""
		}
		return "the diagram does not exist"
	}
	steps := diagrams[i].Steps
	if hasStep && !c.bad.anyHas(place{p.id + "/" + diagramID, "steps"}, len(steps), "id") &&
		!slices.ContainsFunc(steps, func(s step) bool { return s.ID == stepID && stepID != "" }) {
		return "the step does not exist"
	}
	return ""
}

func (c *checker) checkProcess(id string, p *process) {
	file := place{location: id + ".json"}
	innerIDs := make([]string, 0, len(p.Inner))
	for _, d := range p.Inner {
		innerIDs = append(innerIDs, d.id)
		at := place{id + "/" + d.id, "the diagram id"}
		if d.id == id {
			c.add(at.location, "the diagram id %q is already the id of the root diagram", d.id)
		} else if !validID.MatchString(d.id) {
			c.add(at.location, "%s", idMessage(at, d.id))
		}
	}
	innerLost := c.bad.has(file.field("inner"))
	opensLost := false
	for _, d := range p.diagrams(id) {
		at := place{location: id + "/" + d.id}
		c.checkDiagram(at, d.diagram)
		opensLost = opensLost || c.bad.has(at.field("steps"))
		for i, s := range d.Steps {
			inner := at.field("steps").item(i).stepPlace(s.ID).field("inner")
			opensLost = opensLost || c.bad.has(inner)
			if s.Inner != "" && !innerLost && !slices.Contains(innerIDs, s.Inner) {
				c.add(inner.location, "%s %q is not an inner diagram of this process", inner.path, s.Inner)
			}
		}
	}
	if !c.present(file.field("root"), p.Root != nil) || opensLost {
		return
	}
	for _, unopened := range unopenedDiagrams(p) {
		c.add(id+"/"+unopened, "no step opens this diagram, starting from the root diagram")
	}
}

// unopenedDiagrams returns the inner diagrams that the root does not reach. A
// diagram that only an unopened one opens is left out, because it has the same
// cause. In a loop there is no first one, so all of them are returned.
func unopenedDiagrams(p *process) []string {
	opens := map[string][]string{}
	openedByOther := map[string]bool{}
	for _, d := range p.Inner {
		opens[d.id] = openedBy(d.diagram)
		for _, id := range opens[d.id] {
			openedByOther[id] = openedByOther[id] || id != d.id
		}
	}
	reached := map[string]bool{}
	var visit func(ids []string)
	visit = func(ids []string) {
		for _, id := range ids {
			if !reached[id] {
				reached[id] = true
				visit(opens[id])
			}
		}
	}
	visit(openedBy(p.Root))

	var unopened []string
	for _, d := range p.Inner {
		if !reached[d.id] && !openedByOther[d.id] {
			unopened = append(unopened, d.id)
			visit([]string{d.id})
		}
	}
	for _, d := range p.Inner {
		if !reached[d.id] {
			unopened = append(unopened, d.id)
		}
	}
	return unopened
}

func openedBy(d *diagram) []string {
	var ids []string
	for _, s := range d.Steps {
		if s.Inner != "" {
			ids = append(ids, s.Inner)
		}
	}
	return ids
}

func (c *checker) checkDiagram(at place, d *diagram) {
	c.required(at.field("title"), d.Title)
	c.required(at.field("intro"), d.Intro)
	c.oneOf(at.field("colour"), d.Colour, colours)
	c.checkIcon(at.field("icon"), d.Icon)
	c.present(at.field("steps"), len(d.Steps) > 0)
	for i := range d.Steps {
		s := &d.Steps[i]
		c.checkStep(at.field("steps").item(i).stepPlace(s.ID), s)
	}

	steps := c.uniqueSteps(at, d.Steps)
	stepsLost := c.bad.anyHas(at.field("steps"), len(d.Steps), "id")
	c.checkWaysOut(at, steps, d.Arrows)
	c.checkCells(at.location, steps)
	for i, a := range d.Arrows {
		c.checkArrow(at.field("arrows").item(i).arrowPlace(a.From), a, steps, stepsLost)
	}
}

// uniqueSteps keeps the first step of each id, and reports the repeated ids.
func (c *checker) uniqueSteps(at place, all []step) []*step {
	count := map[string]int{}
	steps := make([]*step, 0, len(all))
	for i := range all {
		s := &all[i]
		count[s.ID]++
		switch {
		case s.ID == "" || count[s.ID] == 1:
			steps = append(steps, s)
		case count[s.ID] == 2:
			c.add(at.stepPlace(s.ID).location, "the step id %q is repeated in this diagram", s.ID)
		}
	}
	return steps
}

func (c *checker) checkStep(at place, s *step) {
	c.checkID(at.field("id"), s.ID)
	c.checkPosition(at, s)
	if c.oneOf(at.field("kind"), s.Kind, kinds) {
		if continues(s.Kind) {
			c.required(at.field("actor"), s.Actor)
		}
		if s.Kind != "end" {
			c.present(at.field("citations"), len(s.Citations) > 0)
		}
	}
	c.checkActor(at.field("actor"), s.Actor)
	c.checkIcon(at.field("icon"), s.Icon)
	c.required(at.field("title"), s.Title)
	c.required(at.field("summary"), s.Summary)
	for i, e := range s.Examples {
		at := at.field("examples").item(i)
		c.required(at.field("situation"), e.Situation)
		c.required(at.field("result"), e.Result)
		if e.Tone != "" {
			c.oneOf(at.field("tone"), e.Tone, tones)
		}
	}
	for i, cited := range s.Citations {
		c.checkCitation(at.field("citations").item(i), cited)
	}
	for i, test := range s.Tests {
		c.checkTest(at.field("tests").item(i), test)
	}
}

// continues says if a step needs an actor and a way out.
func continues(kind string) bool { return kind == "action" || kind == "decision" }

func (c *checker) checkPosition(at place, s *step) {
	if c.present(at.field("row"), s.Row != nil) && *s.Row < 0 {
		c.add(at.location, "%s %d is not valid; the first row is 0", at.field("row").path, *s.Row)
	}
	if c.present(at.field("column"), s.Column != nil) && !validColumn(*s.Column) {
		c.add(at.location, "%s %d is not valid; use 0 or 1", at.field("column").path, *s.Column)
	}
}

func (c *checker) checkWaysOut(at place, steps []*step, arrows []arrow) {
	if c.bad.anyHas(at.field("arrows"), len(arrows), "from") {
		return
	}
	left := map[string]bool{}
	for _, a := range arrows {
		left[a.From] = true
	}
	for _, s := range steps {
		if s.ID != "" && !left[s.ID] && continues(s.Kind) {
			c.add(at.stepPlace(s.ID).location, "no arrow goes out of this %s", s.Kind)
		}
	}
}

func (c *checker) checkArrow(at place, a arrow, steps []*step, stepsLost bool) {
	from := c.arrowEnd(at.field("from"), a.From, steps, stepsLost)
	to := c.arrowEnd(at.field("to"), a.To, steps, stepsLost)
	routeOK := c.oneOf(at.field("route"), a.Route, routes)
	if a.Lane != nil {
		lane := at.field("lane").path
		if *a.Lane != 1 && *a.Lane != 2 {
			c.add(at.location, "%s %d is not valid; use 1 or 2", lane, *a.Lane)
		} else if *a.Lane == 2 && routeOK && a.Route != "left" && a.Route != "right" {
			c.add(at.location, "%s 2 is only for the routes left and right, not %s", lane, a.Route)
		}
	}
	if from != nil && to != nil && routeOK {
		c.checkWay(at, a, from, to, steps)
	}
}

func (c *checker) arrowEnd(at place, id string, steps []*step, stepsLost bool) *step {
	if !c.required(at, id) {
		return nil
	}
	i := slices.IndexFunc(steps, func(s *step) bool { return s.ID == id })
	if i >= 0 {
		return steps[i]
	}
	if !stepsLost {
		c.add(at.location, "%s %q is not a step of this diagram", at.path, id)
	}
	return nil
}
