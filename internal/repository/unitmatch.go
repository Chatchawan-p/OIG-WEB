package repository

import (
	"regexp"
	"strings"
	"unicode"
)

// UnitPattern returns a case-insensitive regular expression that matches a member's
// free-text unit against a selected unit name. Legacy data wrote the same unit several
// ways ("D.O.A", "D.O.A.", "DOA") and sometimes listed several units separated by "," or
// "/", so dots and spaces are ignored and each unit is matched as a whole entry.
// An empty or unusable filter returns an empty pattern, meaning "no unit filter".
func UnitPattern(unit string) string {
	var parts []string
	for _, r := range unit {
		if r == '.' || unicode.IsSpace(r) {
			continue
		}
		parts = append(parts, regexp.QuoteMeta(string(r)))
	}
	if len(parts) == 0 {
		return ""
	}
	return `(?i)(^|[,/])\s*` + strings.Join(parts, `[.\s]*`) + `[.\s]*($|[,/])`
}
