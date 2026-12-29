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
		if meta.Language == "python" {
			m.byPath[pyModuleName(meta.Path)] = meta.Path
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

// importName is the module name seen from its source root: the directory above
// the outermost package that has an __init__.py. Namespace packages have none,
// so for them only the conventional src/ root is recognized.
func (m *pyModules) importName(full string) string {
	top := full
	if !m.isPackage(full) {
		top = pyParent(full)
	}
	if !m.isPackage(top) {
		return strings.TrimPrefix(full, "src.")
	}
	for m.isPackage(pyParent(top)) {
		top = pyParent(top)
	}
	if root := pyParent(top); root != "" {
		return strings.TrimPrefix(full, root+".")
	}
	return full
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
	// Python puts a script's own directory on sys.path, but not a package's.
	if !m.isPackage(pkg) {
		if file, symbol, ok := pySplit(m.byPath, pyJoin(pkg, imp)); ok && file != fromPath {
			return file, symbol, true
		}
	}
	if file, symbol, ok := pySplit(m.byPath, imp); ok {
		return file, symbol, true
	}
	return pySplit(m.byName, imp)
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
