package extract

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/carlosneir4/tu-agent/internal/graph"
)

// pyModules finds the repo file behind a Python import.
type pyModules struct {
	// byPath: dotted repo path -> file (src.billing.invoice; a package is its __init__.py).
	byPath map[string]string
	// byName: name as imported -> file, for packages below a source root
	// (src/billing/invoice.py is billing.invoice). "" marks an ambiguous name.
	byName map[string]string
}

func newPyModules(metas []graph.FileMeta) *pyModules {
	m := &pyModules{byPath: map[string]string{}, byName: map[string]string{}}
	for _, meta := range metas {
		if meta.Language != "python" {
			continue
		}
		// billing/__init__.py wins over billing.py, as in Python.
		name := pyModuleName(meta.Path)
		if !m.isPackage(name) {
			m.byPath[name] = meta.Path
		}
	}
	for full, file := range m.byPath {
		name := m.importName(full)
		if name == "" || name == full {
			continue
		}
		if _, taken := m.byName[name]; taken {
			file = ""
		}
		m.byName[name] = file
	}
	return m
}

func pyModuleName(relPath string) string {
	name := strings.TrimSuffix(filepath.ToSlash(relPath), ".py")
	if name == "__init__" {
		return ""
	}
	return strings.ReplaceAll(strings.TrimSuffix(name, "/__init__"), "/", ".")
}

func (m *pyModules) isPackage(dotted string) bool {
	return path.Base(filepath.ToSlash(m.byPath[dotted])) == "__init__.py"
}

// importName is the module name seen from its source root: the conventional src/
// directory, or else the one above the outermost package with an __init__.py.
// Only src/ reveals namespace packages, which have no __init__.py.
func (m *pyModules) importName(full string) string {
	root := full
	if !m.isPackage(full) {
		root = pyParent(full)
	}
	regular := m.isPackage(root)
	for root != "" && m.isPackage(root) {
		root = pyParent(root)
	}
	if src, _, ok := pyCutSrc(root); ok {
		root = src
	} else if !regular {
		return full
	}
	return strings.TrimPrefix(full, root+".")
}

// pyCutSrc splits a dotted path after its last src directory: a.src.acme gives
// a.src and acme.
func pyCutSrc(dotted string) (src, below string, ok bool) {
	i := strings.LastIndex("."+dotted+".", ".src.")
	if i < 0 {
		return "", "", false
	}
	end := i + len("src")
	return dotted[:end], strings.TrimPrefix(dotted[end:], "."), true
}

func pyParent(dotted string) string {
	i := strings.LastIndex(dotted, ".")
	if i < 0 {
		return ""
	}
	return dotted[:i]
}

// resolve maps one import of fromPath, as ParsePython records it, to a repo file
// and the symbol taken from it ("" when the import names the module itself).
func (m *pyModules) resolve(fromPath, imp string) (file, symbol string, ok bool) {
	dir := path.Dir(filepath.ToSlash(fromPath))
	pkg := ""
	if dir != "." {
		pkg = strings.ReplaceAll(dir, "/", ".")
	}
	if name := strings.TrimLeft(imp, "."); name != imp {
		for up := len(imp) - len(name); up > 1; up-- {
			if pkg == "" {
				return "", "", false // above the repo root
			}
			pkg = pyParent(pkg)
		}
		return pySplit(m.byPath, pyJoin(pkg, name))
	}
	// Python puts a script's own directory on sys.path, but not a package's. A
	// folder below src/ is a package even without an __init__.py.
	_, below, _ := pyCutSrc(pkg)
	if !m.isPackage(pkg) && below == "" {
		if file, symbol, ok := pySplit(m.byPath, pyJoin(pkg, imp)); ok && file != fromPath {
			return file, symbol, true
		}
	}
	if file, symbol, ok := pySplit(m.byPath, imp); ok {
		return file, symbol, true
	}
	return pySplit(m.byName, imp)
}

// pyBinding is what one import of a file refers to: a repo module (symbol ""), a
// symbol of it, every symbol of it ("*"), or, with no file, an external name.
type pyBinding struct{ file, symbol, external string }

// pyBindings resolves imports across the repo's Python files.
type pyBindings struct {
	byFile map[string][]pyBinding
	// defined holds node IDs, to tell a definition from a re-export.
	defined map[string]string
}

// follow traces a symbol through re-exports (from .base import Base in an
// __init__.py) to where it is defined. A symbol that is neither defined nor
// re-exported, such as a constant, is returned as given.
func (p *pyBindings) follow(b pyBinding, seen map[pyBinding]bool) pyBinding {
	if b.file == "" || b.symbol == "" || b.symbol == "*" || seen[b] || p.has(b) {
		return b
	}
	seen[b] = true
	for _, via := range p.byFile[b.file] {
		switch {
		case via.file == "" && via.external[strings.LastIndex(via.external, ".")+1:] == b.symbol:
			return via
		case via.file != "" && via.symbol == b.symbol:
			return p.follow(via, seen)
		case via.file != "" && via.symbol == "" && pyModuleBase(via.file) == b.symbol:
			return via
		}
	}
	for _, via := range p.byFile[b.file] {
		if via.symbol == "*" {
			if end := p.follow(pyBinding{file: via.file, symbol: b.symbol}, seen); end.external != "" || p.has(end) {
				return end
			}
		}
	}
	return b
}

func (p *pyBindings) has(b pyBinding) bool {
	_, ok := p.defined[b.file+"::"+b.symbol]
	return ok
}

// pyModuleBase is the last part of a module's name: queue for billing/queue.py.
func pyModuleBase(file string) string {
	name := pyModuleName(file)
	return name[strings.LastIndex(name, ".")+1:]
}

// pyVisible reports whether a call in fromPath to recv.name can reach methodID
// because of what fromPath imports. A distinctive name only needs its file to be
// imported. The method names of builtin types (pop, update) need the class
// itself, or their module as the receiver.
func (st *symbolTable) pyVisible(fromPath, methodID, recv string, distinctive bool) bool {
	file := st.fileOf[methodID]
	if distinctive && st.pyImported[fromPath][file] {
		return true
	}
	name := strings.TrimPrefix(methodID, file+"::")
	owner := ""
	if i := strings.LastIndex(name, "."); i >= 0 {
		owner = name[:i]
	}
	for _, b := range st.pyBound[fromPath] {
		if b.file != file {
			continue
		}
		if distinctive {
			return true // reached through a re-export
		}
		if owner != "" && (b.symbol == owner || b.symbol == "*") {
			return true
		}
		if owner == "" && b.symbol == "" && recv[strings.LastIndex(recv, ".")+1:] == pyModuleBase(file) {
			return true
		}
	}
	return false
}

func pyJoin(pkg, name string) string {
	if pkg == "" {
		return name
	}
	return pkg + "." + name
}

// pySplit looks name up as a module, then as module + symbol.
func pySplit(modules map[string]string, name string) (file, symbol string, ok bool) {
	if file := modules[name]; file != "" {
		return file, "", true
	}
	parent := pyParent(name)
	if file := modules[parent]; parent != "" && file != "" {
		return file, name[len(parent)+1:], true
	}
	return "", "", false
}

// pyBuiltinMethods are methods of the builtin containers, strings and files.
// `items.pop()` is far more often a list than the one project class with a pop.
var pyBuiltinMethods = func() map[string]bool {
	const names = `append clear copy count extend index insert pop remove reverse sort
		get items keys popitem setdefault update values
		add difference discard intersection issubset issuperset union
		decode encode endswith find format isdigit join lower lstrip partition replace
		rstrip split splitlines startswith strip title upper
		close flush read readline readlines seek tell write writelines`
	set := map[string]bool{}
	for _, n := range strings.Fields(names) {
		set[n] = true
	}
	return set
}()
