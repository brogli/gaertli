// Command licensecheck checks the licence of every dependency shipped in the
// app against an allow-list and writes THIRD-PARTY-NOTICES.txt.
package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// AllowedLicences are the SPDX IDs of the permissive licences a shipped
// dependency may carry.
var AllowedLicences = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "ISC", "0BSD", "Apache-2.0", "PSF-2.0", "Unlicense"}

// FontLicence is the licence a bundled font may carry besides the
// AllowedLicences; FontPackages are the packages that ship one.
const FontLicence = "OFL-1.1"

var FontPackages = []string{"@fontsource-variable/inter", "@fontsource-variable/jetbrains-mono"}

// exception is what a package shipped unmodified may carry besides the
// AllowedLicences: one weak-copyleft licence expression, and the notice
// header replacing its "name version / licence" header; %[1]s is the version.
type exception struct{ licence, noticeHeader string }

var exceptions = map[string]exception{
	"elkjs": {
		licence: "EPL-2.0 OR GPL-3.0-or-later",
		noticeHeader: `elkjs %[1]s
EPL-2.0 (offered as "EPL-2.0 OR GPL-3.0-or-later"; Gärtli uses EPL-2.0)

Gärtli includes elkjs unmodified, in minified form. Its source code is
available under the Eclipse Public License 2.0 at
https://github.com/kieler/elkjs (tag %[1]s). Its layout code is generated
from the Eclipse Layout Kernel, source at https://github.com/eclipse-elk/elk.`,
	},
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
	if e, ok := exceptions[d.Name]; ok && e.licence == d.Licence {
		return true
	}
	return slices.ContainsFunc(alternatives(d.Licence), func(l string) bool { return slices.Contains(AllowedLicences, l) })
}

// alternatives returns the IDs of an SPDX choice "A OR B", optionally in one
// pair of parentheses, or none for any other expression (AND, WITH, nesting).
func alternatives(expression string) []string {
	if inner, ok := strings.CutPrefix(expression, "("); ok {
		if expression, ok = strings.CutSuffix(inner, ")"); !ok {
			return nil
		}
	}
	ids := strings.Split(expression, " OR ")
	if slices.ContainsFunc(ids, func(id string) bool { return id == "" || strings.ContainsAny(id, " ()") }) {
		return nil
	}
	return ids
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
		if e, ok := exceptions[d.Name]; ok {
			header = fmt.Sprintf(e.noticeHeader, d.Version)
		}
		paragraphs[i] = fmt.Sprintf("%s\n\n%s", header, strings.TrimSpace(d.Text))
	}
	return strings.Join(paragraphs, noticeSeparator) + "\n"
}
