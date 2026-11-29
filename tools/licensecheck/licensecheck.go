// Command licensecheck checks the licence of every dependency shipped in the
// app against an allow-list and writes THIRD-PARTY-NOTICES.txt.
package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// AllowedLicences are the SPDX IDs of the permissive licences a shipped
// dependency may carry.
var AllowedLicences = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "ISC", "0BSD", "Apache-2.0", "PSF-2.0", "Unlicense"}

// WeakCopyleft maps a package shipped unmodified to the one weak-copyleft
// licence expression it may carry.
var WeakCopyleft = map[string]string{"elkjs": "EPL-2.0 OR GPL-3.0-or-later"}

// FontLicence is the licence a bundled font may carry besides the
// AllowedLicences; FontPackages are the packages that ship one.
const FontLicence = "OFL-1.1"

var FontPackages = []string{"@fontsource-variable/inter", "@fontsource-variable/jetbrains-mono"}

// noticeHeaders replace a package's "name version / licence" header in the
// notices; %[1]s is the version.
var noticeHeaders = map[string]string{
	"elkjs": `elkjs %[1]s
EPL-2.0 (offered as "EPL-2.0 OR GPL-3.0-or-later"; Gärtli uses EPL-2.0)

Gärtli includes elkjs unmodified, in minified form. Its source code is
available under the Eclipse Public License 2.0 at
https://github.com/kieler/elkjs (tag %[1]s). Its layout code is generated
from the Eclipse Layout Kernel, source at https://github.com/eclipse-elk/elk.`,
}

// Dependency is one Go package or JS package with its licence. File is the
// licence file, or the package directory to search for one; Text is its
// content, filled by loadTexts.
type Dependency struct {
	Name, Version, Licence, File, Text string
}

// Check reports every dependency whose licence isn't allowed for it.
func Check(deps []Dependency) (violations []Dependency) {
	for _, d := range deps {
		if !allowed(d) {
			violations = append(violations, d)
		}
	}
	return violations
}

func allowed(d Dependency) bool {
	if d.Licence == FontLicence {
		return slices.Contains(FontPackages, d.Name)
	}
	if WeakCopyleft[d.Name] == d.Licence {
		return true
	}
	return slices.ContainsFunc(alternatives(d.Licence), func(l string) bool { return slices.Contains(AllowedLicences, l) })
}

// licenceChoice matches licence IDs joined by " OR ", optionally in one pair
// of outer parentheses; AND, WITH and nesting don't match.
var licenceChoice = regexp.MustCompile(`^(?:\((` + orIDs + `)\)|(` + orIDs + `))$`)

const orIDs = `[\w.+-]+(?: OR [\w.+-]+)*`

// alternatives returns the IDs of an SPDX choice "(A OR B)", or none for any
// other expression.
func alternatives(expression string) []string {
	m := licenceChoice.FindStringSubmatch(expression)
	if m == nil {
		return nil
	}
	return strings.Split(m[1]+m[2], " OR ")
}

// noticeSeparator divides one dependency's section from the next.
var noticeSeparator = "\n\n" + strings.Repeat("-", 72) + "\n\n"

// Notices renders deps as THIRD-PARTY-NOTICES.txt: per dependency, sorted
// by name, a "name version / licence" header and the licence text.
func Notices(deps []Dependency) string {
	sorted := slices.Clone(deps)
	slices.SortFunc(sorted, func(a, b Dependency) int { return cmp.Compare(a.Name, b.Name) })

	paragraphs := make([]string, len(sorted))
	for i, d := range sorted {
		header := fmt.Sprintf("%s %s\n%s", d.Name, d.Version, d.Licence)
		if note, ok := noticeHeaders[d.Name]; ok {
			header = fmt.Sprintf(note, d.Version)
		}
		paragraphs[i] = fmt.Sprintf("%s\n\n%s", header, strings.TrimSpace(d.Text))
	}
	return strings.Join(paragraphs, noticeSeparator) + "\n"
}
