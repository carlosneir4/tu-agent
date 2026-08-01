package crystallize

import "regexp"

var validSkillNameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidSkillName reports whether name is a valid curated skill name: kebab-case,
// full-string match, no trimming or normalization. It gates names being SAVED;
// it is distinct from cmd/tu-agent's invalidSkillName, the looser (and inverted)
// path-segment guard that must keep accepting legacy non-kebab names at
// materialize time.
func ValidSkillName(name string) bool {
	return validSkillNameRe.MatchString(name)
}
