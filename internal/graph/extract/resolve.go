package extract

import (
	"sort"
	"strings"

	"github.com/carlosneir4/tu-agent/internal/graph"
)

const maxAmbiguous = 5

type symbolTable struct {
	byFQN      map[string]string
	bySimple   map[string][]string
	byPkg      map[string][]string
	pkgOf      map[string]string
	fileOf     map[string]string
	methodsOf  map[string][]string
	methByName map[string][]string
	testByName map[string][]string
	// pyImported: Python file -> repo files it imports.
	pyImported map[string]map[string]bool
	// pyBound: Python file -> what each of its imports refers to.
	pyBound map[string][]pyBinding
	// pyInRepo: rewritten Python imports whose module is a repo file.
	pyInRepo map[string]bool
}

func buildSymbols(nodes []graph.Node, metas []graph.FileMeta) *symbolTable {
	pkgByPath := map[string]string{}
	for _, m := range metas {
		pkgByPath[m.Path] = m.Package
	}
	st := &symbolTable{
		byFQN: map[string]string{}, bySimple: map[string][]string{},
		byPkg: map[string][]string{}, pkgOf: map[string]string{},
		fileOf: map[string]string{}, methodsOf: map[string][]string{},
		methByName: map[string][]string{}, testByName: map[string][]string{},
		pyImported: map[string]map[string]bool{}, pyBound: map[string][]pyBinding{}, pyInRepo: map[string]bool{},
	}
	for _, n := range nodes {
		st.fileOf[n.ID] = n.Path
		switch n.Kind {
		case graph.KindClass, graph.KindTest:
			pkg := pkgByPath[n.Path]
			st.pkgOf[n.ID] = pkg
			simple := n.Name
			st.bySimple[simple] = append(st.bySimple[simple], n.ID)
			st.byPkg[pkg] = append(st.byPkg[pkg], n.ID)
			fqn := simple
			if pkg != "" {
				fqn = pkg + "." + simple
			}
			st.byFQN[fqn] = n.ID
			if n.Kind == graph.KindTest {
				st.testByName[simple] = append(st.testByName[simple], n.ID)
			}
		case graph.KindFunction:
			if dot := strings.LastIndex(n.Name, "."); dot > 0 {
				owner := n.Path + "::" + n.Name[:dot]
				st.methodsOf[owner] = append(st.methodsOf[owner], n.ID)
				st.methByName[n.Name[dot+1:]] = append(st.methByName[n.Name[dot+1:]], n.ID)
			} else {
				// Free function (Go/Python): callable by its bare name.
				st.methByName[n.Name] = append(st.methByName[n.Name], n.ID)
			}
		}
	}
	return st
}

// ResolveWithNodes turns refs and import lists into typed edges plus the
// external stub nodes it synthesized. modulePath is the Go module path (from
// go.mod), used to map in-module Go package imports to their files; pass "" for
// non-Go projects.
func ResolveWithNodes(nodes []graph.Node, metas []graph.FileMeta, refs []graph.Ref, modulePath string) ([]graph.Edge, []graph.Node) {
	st := buildSymbols(nodes, metas)
	metas = resolvePyImports(st, metas)
	metaByPath := map[string]graph.FileMeta{}
	for _, m := range metas {
		metaByPath[m.Path] = m
	}

	seen := map[graph.Edge]bool{}
	var edges []graph.Edge
	var stubNodes []graph.Node
	add := func(e graph.Edge) {
		if e.From == "" || e.To == "" || e.From == e.To || seen[e] {
			return
		}
		seen[e] = true
		edges = append(edges, e)
	}

	// filesByPkg maps a package (repo-relative path, as set by the extractor) to
	// the files that compose it. Go imports resolve at file granularity through
	// this map, so a package of pure functions (no type nodes) is still linked.
	filesByPkg := map[string][]string{}
	for _, m := range metas {
		filesByPkg[m.Package] = append(filesByPkg[m.Package], m.Path)
	}

	// 1. File-level imports edges.
	for _, m := range metas {
		for _, imp := range m.Imports {
			// Go: imports are package paths. An in-module import (prefixed by the
			// module path) maps to a repo-relative package; everything else
			// (stdlib, third-party) is external and produces no edge.
			if m.Language == "go" {
				if modulePath == "" {
					continue
				}
				rel, ok := strings.CutPrefix(imp, modulePath+"/")
				if !ok {
					if imp != modulePath {
						continue
					}
					rel = "" // import of the module root package
				}
				for _, p := range filesByPkg[rel] {
					add(graph.Edge{From: m.Path, To: p, Kind: graph.EdgeImports, Confidence: graph.ConfExact})
				}
				continue
			}
			if m.Language == "python" {
				continue // linked below, from pyImported
			}
			if pkg, ok := strings.CutSuffix(imp, ".*"); ok {
				for _, id := range st.byPkg[pkg] {
					add(graph.Edge{From: m.Path, To: st.fileOf[id], Kind: graph.EdgeImports, Confidence: graph.ConfExact})
				}
				continue
			}
			if id, ok := st.byFQN[imp]; ok {
				add(graph.Edge{From: m.Path, To: st.fileOf[id], Kind: graph.EdgeImports, Confidence: graph.ConfExact})
			}
		}
	}

	for from, files := range st.pyImported {
		for to := range files {
			add(graph.Edge{From: from, To: to, Kind: graph.EdgeImports, Confidence: graph.ConfExact})
		}
	}

	// 2a. Resolve inheritance refs first so parentsOf is available to calls.
	for _, r := range refs {
		if r.Kind != graph.EdgeExtends && r.Kind != graph.EdgeImplements {
			continue
		}
		fromPath := pathOfID(r.FromID)
		meta := metaByPath[fromPath]
		for _, c := range resolveClass(st, meta, fromPath, r.Name) {
			add(graph.Edge{From: r.FromID, To: c.id, Kind: r.Kind, Confidence: c.conf})
		}
	}

	// 2b. Build parentsOf from the resolved inheritance edges.
	parentsOf := map[string][]string{}
	for _, e := range edges {
		if e.Kind == graph.EdgeExtends || e.Kind == graph.EdgeImplements {
			parentsOf[e.From] = append(parentsOf[e.From], e.To)
		}
	}

	// 2c. Resolve calls, with inheritance-aware fallback.
	for _, r := range refs {
		if r.Kind != graph.EdgeCalls {
			continue
		}
		if isLoggerCall(r.Recv, r.Name) {
			continue
		}
		fromPath := pathOfID(r.FromID)
		meta := metaByPath[fromPath]
		guess := meta.Language != "python" || r.Recv == "" || !pyBuiltinMethods[r.Name]
		for _, c := range resolveCall(st, meta, fromPath, r.Name, r.Recv, parentsOf, guess) {
			add(graph.Edge{From: r.FromID, To: c.id, Kind: graph.EdgeCalls, Confidence: c.conf})
		}
	}

	// 2d. Resolve GraphQL fragment spreads by globally-unique fragment name.
	fragmentByName := map[string]string{}
	for _, n := range nodes {
		if n.Kind == graph.KindGraphQLFragment {
			fragmentByName[n.Name] = n.ID
		}
	}
	for _, r := range refs {
		if r.Kind != graph.EdgeSpreads {
			continue
		}
		if id, ok := fragmentByName[r.Name]; ok {
			add(graph.Edge{From: r.FromID, To: id, Kind: graph.EdgeSpreads, Confidence: graph.ConfExact})
		}
	}

	// 2e. Resolve fragment on-types to schema type nodes (by unique type name).
	typesByName := map[string]string{}
	for _, n := range nodes {
		if n.Kind == graph.KindGraphQLType {
			typesByName[n.Name] = n.ID
		}
	}
	for _, n := range nodes {
		if n.Kind != graph.KindGraphQLFragment {
			continue
		}
		if id, ok := typesByName[n.ReturnType]; ok {
			add(graph.Edge{From: n.ID, To: id, Kind: graph.EdgeOnType, Confidence: graph.ConfExact})
		}
	}

	// 3. tested_by from naming convention.
	for _, n := range nodes {
		if n.Kind != graph.KindClass {
			continue
		}
		for _, cand := range []string{n.Name + "Test", n.Name + "Tests", n.Name + "IT", "Test" + n.Name} {
			for _, tid := range st.testByName[cand] {
				add(graph.Edge{From: n.ID, To: tid, Kind: graph.EdgeTestedBy, Confidence: graph.ConfHigh})
			}
		}
	}

	// 3b. TypeScript sibling-test convention: foo.test.ts(x) / foo.spec.ts(x)
	// (also under __tests__/) tests foo.ts(x). File-level edge at ConfHigh.
	fileExists := map[string]bool{}
	for _, m := range metas {
		fileExists[m.Path] = true
	}
	for _, m := range metas {
		if m.Language != "typescript" {
			continue
		}
		for _, srcPath := range tsTestSources(m.Path) {
			if fileExists[srcPath] && srcPath != m.Path {
				add(graph.Edge{From: srcPath, To: m.Path, Kind: graph.EdgeTestedBy, Confidence: graph.ConfHigh})
			}
		}
	}

	// 3c. tested_by fallback for split test classes. A test class not matched by
	// the exact-name convention (§3) but whose suffix-stripped name is a CamelCase
	// prefix of an existing source class plus an aspect — OrderServiceShippingTest
	// for OrderService — is linked when it also references that class (an import
	// edge to its file, or a call edge into its methods). Lower confidence than §3.
	linkedTests := map[string]bool{}
	importPair := map[[2]string]bool{}
	callPair := map[[2]string]bool{}
	for _, e := range edges {
		switch e.Kind {
		case graph.EdgeTestedBy:
			linkedTests[e.To] = true
		case graph.EdgeImports:
			importPair[[2]string{e.From, e.To}] = true
		case graph.EdgeCalls:
			callPair[[2]string{e.From, e.To}] = true
		}
	}
	var classNames []string
	classNodesByName := map[string][]graph.Node{}
	for _, n := range nodes {
		if n.Kind == graph.KindClass {
			if _, seenName := classNodesByName[n.Name]; !seenName {
				classNames = append(classNames, n.Name)
			}
			classNodesByName[n.Name] = append(classNodesByName[n.Name], n)
		}
	}
	for _, tn := range nodes {
		if tn.Kind != graph.KindTest || linkedTests[tn.ID] {
			continue
		}
		base, ok := stripTestSuffix(tn.Name)
		if !ok {
			continue
		}
		name := longestPrefixClass(base, classNames)
		if name == "" {
			continue
		}
		for _, sn := range classNodesByName[name] {
			if hasTestEvidence(tn, sn, st, importPair, callPair) {
				add(graph.Edge{From: sn.ID, To: tn.ID, Kind: graph.EdgeTestedBy, Confidence: graph.ConfMedium})
			}
		}
	}

	// 4. Overrides: for each method of a child class, if a resolved direct parent
	// has a method with the same bare name, link child method -> parent method.
	// parentsOf was built in section 2b.
	for classID, parentIDs := range parentsOf {
		for _, childMethID := range st.methodsOf[classID] {
			childName := childMethID[strings.LastIndex(childMethID, ".")+1:]
			for _, parentID := range parentIDs {
				for _, parentMethID := range st.methodsOf[parentID] {
					parentName := parentMethID[strings.LastIndex(parentMethID, ".")+1:]
					if childName == parentName {
						add(graph.Edge{
							From:       childMethID,
							To:         parentMethID,
							Kind:       graph.EdgeOverrides,
							Confidence: graph.ConfHigh,
						})
					}
				}
			}
		}
	}

	// Synthesize external stub nodes for edge targets named "external::<fqn>".
	known := map[string]bool{}
	for _, n := range nodes {
		known[n.ID] = true
	}
	for _, e := range edges {
		if !strings.HasPrefix(e.To, "external::") || known[e.To] {
			continue
		}
		known[e.To] = true
		stubNodes = append(stubNodes, graph.Node{
			ID:   e.To,
			Kind: graph.KindExternal,
			Name: strings.TrimPrefix(e.To, "external::"),
		})
	}

	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		return string(edges[i].Kind) < string(edges[j].Kind)
	})
	return edges, stubNodes
}

// resolvePyImports records which repo files each Python file imports and returns
// metas with those imports rewritten to the path-based names byFQN uses
// (billing.invoice.Invoice -> src.billing.invoice.Invoice). Third-party imports
// stay as written; the caller's slice is not modified.
func resolvePyImports(st *symbolTable, metas []graph.FileMeta) []graph.FileMeta {
	modules := newPyModules(metas)
	pkgOf := make(map[string]string, len(metas))
	for _, m := range metas {
		pkgOf[m.Path] = m.Package
	}
	bindings := &pyBindings{byFile: map[string][]pyBinding{}, defined: st.fileOf}
	for _, m := range metas {
		if m.Language != "python" {
			continue
		}
		files := map[string]bool{}
		for _, imp := range m.Imports {
			file, symbol, ok := modules.resolve(m.Path, imp)
			switch {
			case ok:
				files[file] = true
				bindings.byFile[m.Path] = append(bindings.byFile[m.Path], pyBinding{file: file, symbol: symbol})
			case !strings.HasPrefix(imp, "."):
				bindings.byFile[m.Path] = append(bindings.byFile[m.Path], pyBinding{external: imp})
			}
		}
		st.pyImported[m.Path] = files
	}

	out := make([]graph.FileMeta, len(metas))
	copy(out, metas)
	for i, m := range out {
		if m.Language != "python" {
			continue
		}
		imports := make([]string, 0, len(m.Imports))
		for _, b := range bindings.byFile[m.Path] {
			b = bindings.follow(b, map[pyBinding]bool{})
			st.pyBound[m.Path] = append(st.pyBound[m.Path], b)
			if b.file == "" {
				imports = append(imports, b.external)
				continue
			}
			name := pkgOf[b.file]
			if b.symbol != "" {
				name += "." + b.symbol
			}
			st.pyInRepo[name] = true
			imports = append(imports, name)
		}
		out[i].Imports = imports
	}
	return out
}

type candidate struct {
	id   string
	conf graph.Confidence
}

func resolveClass(st *symbolTable, meta graph.FileMeta, fromPath, name string) []candidate {
	if strings.Contains(name, ".") {
		if id, ok := st.byFQN[name]; ok {
			return []candidate{{id, graph.ConfExact}}
		}
		return nil
	}
	for _, id := range st.bySimple[name] {
		if st.fileOf[id] == fromPath {
			return []candidate{{id, graph.ConfExact}}
		}
	}
	if meta.Package != "" {
		if id, ok := st.byFQN[meta.Package+"."+name]; ok {
			return []candidate{{id, graph.ConfExact}}
		}
	}
	var wild []string
	for _, imp := range meta.Imports {
		if strings.HasSuffix(imp, "."+name) {
			if id, ok := st.byFQN[imp]; ok {
				return []candidate{{id, graph.ConfExact}}
			}
			if meta.Language == "python" && st.pyInRepo[imp] {
				return nil // known origin, unknown definition: a namesake would be wrong
			}
			// Named explicitly in imports but not in symbol table: it's external.
			// Emit a stub candidate so the inheritance/import fact survives.
			return []candidate{{"external::" + imp, graph.ConfExact}}
		}
		if pkg, ok := strings.CutSuffix(imp, ".*"); ok {
			if id, ok := st.byFQN[pkg+"."+name]; ok {
				wild = append(wild, id)
			}
		}
	}
	if len(wild) == 1 {
		return []candidate{{wild[0], graph.ConfHigh}}
	}
	if len(wild) > 1 {
		return lowAll(wild)
	}
	global := st.bySimple[name]
	if len(global) == 1 {
		return []candidate{{global[0], graph.ConfHigh}}
	}
	if len(global) >= 2 && len(global) <= maxAmbiguous {
		return lowAll(global)
	}
	return nil
}

// isLoggerCall reports whether a call is a logging-level method invoked on a
// conventionally-named logger receiver (LOGGER.error, log.warn, …). Resolution
// is by method name only — it has no receiver types — so without this guard a
// LOGGER.error() call binds to any visible project method named error(). This
// suppresses the canonical false positive; full receiver-type resolution is
// Phase-3 (LSP) work.
func isLoggerCall(recv, name string) bool {
	switch strings.ToLower(recv) {
	case "log", "logger":
	default:
		return false
	}
	switch name {
	case "error", "warn", "warning", "info", "debug", "trace", "fatal":
		return true
	}
	return false
}

// resolveCall binds a call by method name. guess allows binding to a method that
// is not visible from fromPath when few enough share the name.
func resolveCall(st *symbolTable, meta graph.FileMeta, fromPath, name, recv string, parentsOf map[string][]string, guess bool) []candidate {
	all := st.methByName[name]
	if len(all) == 0 {
		return nil
	}

	// Inheritance-first: if the caller's class inherits a method with this name
	// from a resolved parent, bind to the parent method at ConfMedium. This
	// takes priority over the general visibility check because the call is
	// dispatched through the inheritance chain, not a direct import.
	for classID, parentIDs := range parentsOf {
		if st.fileOf[classID] != fromPath {
			continue
		}
		for _, parentID := range parentIDs {
			for _, methID := range st.methodsOf[parentID] {
				methName := methID[strings.LastIndex(methID, ".")+1:]
				if methName == name {
					return []candidate{{methID, graph.ConfMedium}}
				}
			}
		}
	}

	visible := func(methodID string) bool {
		mPath := st.fileOf[methodID]
		if mPath == fromPath {
			return true
		}
		if meta.Language == "python" {
			return st.pyVisible(fromPath, methodID, recv, guess)
		}
		for _, id := range st.byPkg[meta.Package] {
			if st.fileOf[id] == mPath {
				return true
			}
		}
		for _, imp := range meta.Imports {
			if pkg, ok := strings.CutSuffix(imp, ".*"); ok {
				for _, id := range st.byPkg[pkg] {
					if st.fileOf[id] == mPath {
						return true
					}
				}
			} else if id, ok := st.byFQN[imp]; ok && st.fileOf[id] == mPath {
				return true
			}
		}
		return false
	}
	var vis []string
	for _, id := range all {
		if visible(id) {
			vis = append(vis, id)
		}
	}
	if len(vis) == 0 && !guess {
		return nil
	}
	switch {
	case len(vis) == 1:
		return []candidate{{vis[0], graph.ConfHigh}}
	case len(vis) >= 2 && len(vis) <= maxAmbiguous:
		return lowAll(vis)
	case len(vis) == 0 && len(all) == 1:
		return []candidate{{all[0], graph.ConfMedium}}
	case len(vis) == 0 && len(all) <= maxAmbiguous:
		return lowAll(all)
	}
	return nil
}

func lowAll(ids []string) []candidate {
	out := make([]candidate, 0, len(ids))
	for _, id := range ids {
		out = append(out, candidate{id, graph.ConfLow})
	}
	return out
}

// stripTestSuffix removes a trailing Test/Tests/IT marker from a test class
// name, returning the base name and whether a marker was present. The longest
// marker is tried first so "FooTests" yields "Foo".
func stripTestSuffix(name string) (string, bool) {
	for _, suf := range []string{"Tests", "Test", "IT"} {
		if base, ok := strings.CutSuffix(name, suf); ok && base != "" {
			return base, true
		}
	}
	return name, false
}

// hasTestEvidence reports whether test class tn references source class sn: an
// import edge from tn's file to sn's file, or a call edge from a method of tn to
// a method of sn. importPair is keyed {fromFile, toFile}; callPair {fromMethodID,
// toMethodID}.
func hasTestEvidence(tn, sn graph.Node, st *symbolTable, importPair, callPair map[[2]string]bool) bool {
	if importPair[[2]string{tn.Path, sn.Path}] {
		return true
	}
	for _, tm := range st.methodsOf[tn.ID] {
		for _, sm := range st.methodsOf[sn.ID] {
			if callPair[[2]string{tm, sm}] {
				return true
			}
		}
	}
	return false
}

// longestPrefixClass returns the longest name in classNames that is a CamelCase
// prefix of base: base starts with the name, base is strictly longer, and the
// next byte in base begins a new CamelCase word (ASCII A-Z). Returns "" when
// none qualifies. The ASCII boundary check is deliberately conservative; a
// non-ASCII boundary is treated as no match.
func longestPrefixClass(base string, classNames []string) string {
	best := ""
	for _, c := range classNames {
		if len(c) >= len(base) || !strings.HasPrefix(base, c) {
			continue
		}
		if next := base[len(c)]; next < 'A' || next > 'Z' {
			continue
		}
		if len(c) > len(best) {
			best = c
		}
	}
	return best
}

func pathOfID(id string) string {
	path, _, _ := strings.Cut(id, "::")
	return path
}
