package docsite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/carlosneir4/tu-agent/internal/codegen"
)

const (
	sourceDir        = "docs/wiki/source"
	indexFile        = "index.json"
	fingerprintsFile = "fingerprints.json"
)

type index struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Language    string     `json:"language"`
	Actors      []actor    `json:"actors"`
	Areas       []area     `json:"areas"`
	Path        *pathStrip `json:"path"`
	Notes       []note     `json:"notes"`
	Rules       *rules     `json:"rules"`
}

type actor struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Icon      string `json:"icon"`
	Highlight bool   `json:"highlight"`
}

type area struct {
	Title     string         `json:"title"`
	Colour    string         `json:"colour"`
	Processes []processEntry `json:"processes"`
}

type processEntry struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

type pathStrip struct {
	Title string     `json:"title"`
	Items []pathItem `json:"items"`
}

type pathItem struct {
	Label  string `json:"label"`
	Icon   string `json:"icon"`
	Colour string `json:"colour"`
	Actor  string `json:"actor"`
	Link   string `json:"link"`
}

type note struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Link  string `json:"link"`
}

type rules struct {
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Icon        string      `json:"icon"`
	Groups      []ruleGroup `json:"groups"`
}

type ruleGroup struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Colour      string     `json:"colour"`
	Icon        string     `json:"icon"`
	Items       []ruleItem `json:"items"`
}

type ruleItem struct {
	Text string `json:"text"`
	Link string `json:"link"`
}

type process struct {
	Root  *diagram    `json:"root"`
	Inner diagramList `json:"inner"`
}

// diagramList is a JSON object whose names are diagram ids. A slice keeps the
// order of the file.
type diagramList []namedDiagram

type namedDiagram struct {
	id string
	*diagram
}

type diagram struct {
	Title  string  `json:"title"`
	Intro  string  `json:"intro"`
	Colour string  `json:"colour"`
	Icon   string  `json:"icon"`
	Steps  []step  `json:"steps"`
	Arrows []arrow `json:"arrows"`
}

// Row and Column are pointers because a missing one must not become 0.
type step struct {
	ID        string     `json:"id"`
	Row       *int       `json:"row"`
	Column    *int       `json:"column"`
	Kind      string     `json:"kind"`
	Actor     string     `json:"actor"`
	Icon      string     `json:"icon"`
	Title     string     `json:"title"`
	Summary   string     `json:"summary"`
	Inner     string     `json:"inner"`
	Rule      string     `json:"rule"`
	Warning   string     `json:"warning"`
	Note      string     `json:"note"`
	Examples  []example  `json:"examples"`
	Symbol    string     `json:"symbol"`
	Citations []citation `json:"citations"`
	Tests     []testRef  `json:"tests"`
}

type example struct {
	Situation string `json:"situation"`
	Result    string `json:"result"`
	Tone      string `json:"tone"`
}

type citation struct {
	File  string `json:"file"`
	Find  string `json:"find"`
	Lines int    `json:"lines"`
}

type testRef struct {
	File  string `json:"file"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

type arrow struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Route string `json:"route"`
	Lane  *int   `json:"lane"`
	Label string `json:"label"`
}

// source is the content of the source folder.
type source struct {
	index         index
	indexProblems []Problem
	processes     []processFile
	unlisted      []string
	bad           badPlaces
	// processesLost means that the index has a process whose id is unknown.
	processesLost bool
}

// processFile is a process of the index. content is nil when it has no file.
type processFile struct {
	id       string
	content  *process
	problems []Problem
	// rejected means that the id is not valid, so no file was read for it.
	rejected bool
}

// folder reads only regular files of the source folder, so a symbolic link
// cannot lead to a file outside it.
type folder struct {
	fsys    fs.FS
	entries []fs.DirEntry
	bad     badPlaces
}

func readSource(root string) (*source, error) {
	repo, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("docsite.readSource: %w", err)
	}
	defer repo.Close()
	dir, err := repo.OpenRoot(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("docsite.readSource: opening the folder %s: %w", sourceDir, err)
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("docsite.readSource: listing %s: %w", sourceDir, err)
	}
	return folder{dir.FS(), entries, badPlaces{}}.readAll()
}

func (f folder) readAll() (*source, error) {
	src := &source{bad: f.bad}
	found, problems, err := f.read(indexFile, "", &src.index)
	if err != nil {
		return nil, err
	}
	if !found {
		problems = f.unusable(indexFile, "the file does not exist")
	}
	src.indexProblems = problems

	listed := map[string]bool{}
	areas := place{indexFile, "areas"}
	src.processesLost = f.bad.has(areas)
	for i, a := range src.index.Areas {
		list := areas.item(i).field("processes")
		src.processesLost = src.processesLost || f.bad.anyHas(list, len(a.Processes), "id")
		for j, entry := range a.Processes {
			at := list.item(j).field("id")
			if f.bad.has(at) {
				continue
			}
			message := processIDMistake(at, entry.ID, listed)
			if message != "" {
				src.indexProblems = append(src.indexProblems, Problem{indexFile, message})
			}
			if listed[entry.ID] {
				continue
			}
			listed[entry.ID] = true
			p := processFile{id: entry.ID, rejected: true}
			if message == "" {
				if p, err = f.readProcess(entry.ID); err != nil {
					return nil, err
				}
			}
			src.processes = append(src.processes, p)
		}
	}
	if !src.processesLost {
		src.unlisted = f.unlisted(listed)
	}
	return src, nil
}

func processIDMistake(at place, id string, listed map[string]bool) string {
	switch {
	case id == "":
		return missingMessage(at)
	case listed[id]:
		return fmt.Sprintf("%s %q is repeated", at.path, id)
	case !validID.MatchString(id):
		return idMessage(at, id)
	case id+".json" == indexFile || id+".json" == fingerprintsFile:
		return fmt.Sprintf("%s %q is reserved for another file", at.path, id)
	}
	return ""
}

func (f folder) readProcess(id string) (processFile, error) {
	content := &process{}
	found, problems, err := f.read(id+".json", id, content)
	if err != nil || !found {
		return processFile{id: id}, err
	}
	return processFile{id: id, content: content, problems: problems}, nil
}

// read finds the file by its exact name in the folder list, so the answer is
// the same on systems that ignore upper and lower case.
func (f folder) read(name, processID string, dst any) (found bool, problems []Problem, err error) {
	i := slices.IndexFunc(f.entries, func(e fs.DirEntry) bool { return e.Name() == name })
	if i < 0 {
		return false, nil, nil
	}
	if !f.entries[i].Type().IsRegular() {
		return true, f.unusable(name, "this is not a regular file"), nil
	}
	data, err := fs.ReadFile(f.fsys, name)
	if err != nil {
		return true, nil, fmt.Errorf("docsite.read: %w", err)
	}
	content, err := parseJSON(data)
	if err != nil {
		return true, f.unusable(name, "the file is not valid JSON: "+err.Error()), nil
	}
	d := &decoder{processID: processID, bad: f.bad}
	d.fill(reflect.ValueOf(dst).Elem(), content, place{location: name})
	return true, d.problems, nil
}

// unusable marks the whole file as bad and returns its only problem.
func (f folder) unusable(name, message string) []Problem {
	f.bad[place{location: name}] = true
	return []Problem{{name, message}}
}

func (f folder) unlisted(listed map[string]bool) []string {
	var names []string
	for _, e := range f.entries {
		name := e.Name()
		ext := path.Ext(name)
		if !strings.EqualFold(ext, ".json") || name == indexFile || name == fingerprintsFile {
			continue
		}
		if ext != ".json" || !listed[strings.TrimSuffix(name, ext)] {
			names = append(names, name)
		}
	}
	return names
}

var validID = regexp.MustCompile(`^[a-z0-9-]+$`)

// place is where a value is: the location that a problem shows, and the path
// of the value from there.
type place struct {
	location string
	path     string
}

func (p place) field(name string) place {
	if p.path != "" {
		name = p.path + "." + name
	}
	return place{p.location, name}
}

func (p place) item(i int) place {
	return place{p.location, fmt.Sprintf("%s[%d]", p.path, i)}
}

// stepPlace keeps the diagram as the location when the step has no id.
func (p place) stepPlace(id string) place {
	if id == "" {
		return p
	}
	return place{location: p.location + "/" + id}
}

func (p place) arrowPlace(from string) place {
	return place{p.stepPlace(from).location, p.path}
}

// badPlaces has every place whose value could not be used. That value already
// has a problem, so the checks stay silent about what depends on it.
type badPlaces map[place]bool

// has says if the value at a place, or a value that contains it, is bad.
func (b badPlaces) has(at place) bool {
	for !b[at] {
		if at.path == "" {
			return false
		}
		at.path = at.path[:max(strings.LastIndexAny(at.path, ".["), 0)]
	}
	return true
}

// anyHas says if the list, or this field of any of its n items, is bad.
func (b badPlaces) anyHas(list place, n int, field string) bool {
	for i := range n {
		if b.has(list.item(i).field(field)) {
			return true
		}
	}
	return b.has(list)
}

type member struct {
	name  string
	value any
}

// jsonObject keeps the order of the file and repeated names. A Go map would
// lose both.
type jsonObject []member

func (o jsonObject) has(name string) bool {
	return slices.ContainsFunc(o, func(m member) bool { return m.name == name })
}

// text returns "" for a value that the decoder does not accept: one that is not
// a text, or that looks like a secret.
func (o jsonObject) text(name string) string {
	for _, m := range o {
		if m.name == name {
			s, _ := m.value.(string)
			if codegen.ContentLikelySecret(s) {
				return ""
			}
			return s
		}
	}
	return ""
}

// decoder fills the source types. The standard decoder stops at the first
// unknown field; this one reports all of them with their step.
type decoder struct {
	processID string
	problems  problemList
	bad       badPlaces
}

func parseJSON(data []byte) (any, error) {
	if bytes.HasPrefix(data, []byte("\ufeff")) {
		return nil, errors.New("it starts with a byte order mark (BOM); save it as UTF-8 without BOM")
	}
	var valid json.RawMessage
	if err := json.Unmarshal(data, &valid); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			before := data[:min(int(syntax.Offset), len(data))]
			return nil, fmt.Errorf("line %d: %w", bytes.Count(before, []byte("\n"))+1, err)
		}
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return parseValue(dec)
}

func parseValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := jsonObject{}
		for dec.More() {
			name, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			object = append(object, member{fmt.Sprint(name), value})
		}
		_, err := dec.Token()
		return object, err
	case json.Delim('['):
		list := []any{}
		for dec.More() {
			value, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err := dec.Token()
		return list, err
	}
	return token, nil
}

func (d *decoder) fill(dst reflect.Value, value any, at place) {
	if list, ok := dst.Addr().Interface().(*diagramList); ok {
		d.fillDiagrams(list, value, at)
		return
	}
	switch dst.Kind() {
	case reflect.Pointer:
		target := reflect.New(dst.Type().Elem())
		d.fill(target.Elem(), value, at)
		if !d.bad[at] {
			dst.Set(target)
		}
	case reflect.Struct:
		if object, ok := value.(jsonObject); ok {
			d.fillStruct(dst, object, at)
			return
		}
		d.wrongType(at, "an object")
	case reflect.Slice:
		list, ok := value.([]any)
		if !ok {
			d.wrongType(at, "a list")
			return
		}
		dst.Set(reflect.MakeSlice(dst.Type(), len(list), len(list)))
		for i, item := range list {
			d.fill(dst.Index(i), item, at.item(i))
		}
	case reflect.String:
		text, ok := value.(string)
		if !ok {
			d.wrongType(at, "a text")
			return
		}
		if codegen.ContentLikelySecret(text) {
			d.bad[at] = true
			d.problems.add(at.location, "%s looks like it has a secret; remove it from the text", at.path)
			return
		}
		dst.SetString(text)
	case reflect.Int:
		number, _ := value.(json.Number)
		n, err := strconv.Atoi(number.String())
		if err != nil {
			d.wrongType(at, "a whole number")
			return
		}
		dst.SetInt(int64(n))
	case reflect.Bool:
		b, ok := value.(bool)
		if !ok {
			d.wrongType(at, "true or false")
			return
		}
		dst.SetBool(b)
	}
}

func (d *decoder) wrongType(at place, want string) {
	d.bad[at] = true
	what := at.path
	if what == "" {
		what = "the content"
	}
	d.problems.add(at.location, "%s must be %s", what, want)
}

func (d *decoder) fillStruct(dst reflect.Value, object jsonObject, at place) {
	names := fieldNames(dst.Type())
	known, repeated, unknown := splitMembers(object, names)

	switch dst.Interface().(type) {
	case diagram:
		if at.path == "root" {
			at = place{location: d.processID + "/" + d.processID}
		}
	case step:
		at = at.stepPlace(known.text("id"))
	case arrow:
		at = at.arrowPlace(known.text("from"))
	}
	for _, name := range repeated {
		d.problems.add(at.location, "field %q appears more than once", at.field(name).path)
	}
	for _, name := range unknown {
		d.problems.add(at.location, "unknown field %q", at.field(name).path)
	}
	for _, m := range known {
		if m.value == nil {
			continue
		}
		d.fill(dst.Field(slices.Index(names, m.name)), m.value, at.field(m.name))
	}
}

func (d *decoder) fillDiagrams(list *diagramList, value any, at place) {
	object, ok := value.(jsonObject)
	if !ok {
		d.wrongType(at, "an object")
		return
	}
	seen := map[string]int{}
	for _, m := range object {
		location := d.processID + "/" + m.name
		seen[m.name]++
		if seen[m.name] > 1 {
			if seen[m.name] == 2 {
				d.problems.add(location, "the diagram id %q is repeated", m.name)
			}
			continue
		}
		content := &diagram{}
		d.fill(reflect.ValueOf(content).Elem(), m.value, place{location: location})
		*list = append(*list, namedDiagram{m.name, content})
	}
}

func fieldNames(t reflect.Type) []string {
	names := make([]string, t.NumField())
	for i := range names {
		names[i] = t.Field(i).Tag.Get("json")
	}
	return names
}

func splitMembers(object jsonObject, names []string) (known jsonObject, repeated, unknown []string) {
	for _, m := range object {
		switch {
		case !slices.Contains(names, m.name):
			unknown = append(unknown, m.name)
		case !known.has(m.name):
			known = append(known, m)
		case !slices.Contains(repeated, m.name):
			repeated = append(repeated, m.name)
		}
	}
	return known, repeated, unknown
}
