// Package limitsdoc reads the option tables of docs/RESOURCE_LIMITS.md, so
// that the tests of the packages that own each default compare it with the
// document through one table grammar.
package limitsdoc

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"
)

// docPath is the location of the resource limits document in the module.
const docPath = "docs/RESOURCE_LIMITS.md"

// cellSpace is the whitespace that pads a cell of a Markdown table.
const cellSpace = " \t\r\n"

// Defaults returns the documented default of each option in the table under
// the level-two heading of docs/RESOURCE_LIMITS.md, read from module, a file
// system rooted at the module directory. A row is an option when its first
// cell is a code span starting with Max. It fails when the heading is missing,
// an option is documented twice, or a default cell does not parse.
func Defaults(module fs.FS, heading string) (map[string]uint64, error) {
	data, err := fs.ReadFile(module, docPath)
	if err != nil {
		return nil, err
	}
	section, ok := sectionUnder(string(data), heading)
	if !ok {
		return nil, fmt.Errorf("%s: heading %q not found", docPath, heading)
	}
	defaults := map[string]uint64{}
	for line := range strings.SplitSeq(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 4 || !strings.HasPrefix(strings.Trim(cells[1], cellSpace), "`Max") {
			continue
		}
		name := strings.Trim(strings.Trim(cells[1], cellSpace), "`")
		if _, dup := defaults[name]; dup {
			return nil, fmt.Errorf("%s#%s: option %s documented twice", docPath, heading, name)
		}
		value, err := parseDefault(cells[2])
		if err != nil {
			return nil, fmt.Errorf("%s#%s: %s: %w", docPath, heading, name, err)
		}
		defaults[name] = value
	}
	return defaults, nil
}

// sectionUnder returns the text of doc between the level-two heading and the
// next one.
func sectionUnder(doc, heading string) (string, bool) {
	_, section, ok := strings.Cut(doc, "\n## "+heading+"\n")
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	return section, ok
}

// parseDefault parses a default cell such as `4 MiB`, `64 KiB`, `16_384` or
// `0`.
func parseDefault(cell string) (uint64, error) {
	text := strings.Trim(cell, cellSpace)
	if len(text) < 3 || text[0] != '`' || text[len(text)-1] != '`' {
		return 0, fmt.Errorf("default %q is not a code span", cell)
	}
	text = text[1 : len(text)-1]
	shift := 0
	if number, ok := strings.CutSuffix(text, " KiB"); ok {
		text, shift = number, 10
	} else if number, ok := strings.CutSuffix(text, " MiB"); ok {
		text, shift = number, 20
	}
	if text == "" || strings.HasPrefix(text, "_") || strings.HasSuffix(text, "_") || strings.Contains(text, "__") {
		return 0, fmt.Errorf("default %q is malformed", cell)
	}
	n, err := strconv.ParseUint(strings.ReplaceAll(text, "_", ""), 10, 64-shift)
	if err != nil {
		return 0, fmt.Errorf("default %q: %w", cell, err)
	}
	return n << shift, nil
}

// CheckDefaults compares the options a package normalized with one table.
// Every option must have exactly one row, and every row must name an option.
func CheckDefaults(tb testing.TB, documented, normalized map[string]uint64) {
	tb.Helper()
	for name, got := range normalized {
		if want, ok := documented[name]; !ok {
			tb.Errorf("%s is not documented", name)
		} else if got != want {
			tb.Errorf("%s: doc default %d, code default %d", name, want, got)
		}
	}
	for name := range documented {
		if _, ok := normalized[name]; !ok {
			tb.Errorf("%s is documented but is not an option", name)
		}
	}
}
